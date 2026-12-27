package quotahistory

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"go.etcd.io/bbolt"
)

var (
	samplesBucket          = []byte("samples")
	mistralCustomersBucket = []byte("mistral_customers")
)

const boltOpenTimeout = 2 * time.Second

// Sample is one poll result for one credential.
type Sample struct {
	T         int64             `json:"t"`
	AuthIndex string            `json:"auth_index"`
	Windows   map[string]Window `json:"windows"`
	Error     string            `json:"error"`
}

// record is the persisted form of a sample. Plan is kept so the account list
// can report a plan after a restart.
type record struct {
	Sample
	Plan string `json:"plan,omitempty"`
	// Routing metadata was absent in older history. Persist the parser's safety
	// information separately so the management sample shape stays stable.
	RoutingVersion   int                 `json:"routing_version,omitempty"`
	RoutingScopes    map[string][]string `json:"routing_scopes,omitempty"`
	EstimatedWindows []string            `json:"estimated_windows,omitempty"`
}

// Store persists samples in bbolt. Keys are an 8-byte big-endian unix-ms
// timestamp followed by the auth index, so a time-range query is one cursor
// seek plus a forward scan, and pruning deletes a key prefix range.
type Store struct {
	db *bbolt.DB
}

// OpenStore opens (or creates) the database at path.
func OpenStore(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" {
		if errMkdir := os.MkdirAll(dir, 0o700); errMkdir != nil {
			return nil, fmt.Errorf("quota-history: create directory: %w", errMkdir)
		}
	}
	db, errOpen := bbolt.Open(path, 0o600, &bbolt.Options{Timeout: boltOpenTimeout})
	if errOpen != nil {
		return nil, fmt.Errorf("quota-history: open %s: %w", path, errOpen)
	}
	errInit := db.Update(func(tx *bbolt.Tx) error {
		_, errCreate := tx.CreateBucketIfNotExists(samplesBucket)
		return errCreate
	})
	if errInit != nil {
		_ = db.Close()
		return nil, fmt.Errorf("quota-history: init %s: %w", path, errInit)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func sampleKey(t int64, authIndex string) []byte {
	key := binary.BigEndian.AppendUint64(make([]byte, 0, 8+len(authIndex)), uint64(t))
	return append(key, authIndex...)
}

func timeKey(t int64) []byte {
	if t < 0 {
		t = 0
	}
	key := make([]byte, 8)
	binary.BigEndian.PutUint64(key, uint64(t))
	return key
}

func (s *Store) put(rec record) error {
	if rec.Windows == nil {
		rec.Windows = map[string]Window{}
	}
	value, errMarshal := json.Marshal(rec)
	if errMarshal != nil {
		return errMarshal
	}
	return s.db.Update(func(tx *bbolt.Tx) error {
		return tx.Bucket(samplesBucket).Put(sampleKey(rec.T, rec.AuthIndex), value)
	})
}

// A damaged row must not move a reading to another account or outside the
// requested time range. All history readers use the same identity check.
func decodeRecord(key, value []byte) (record, bool) {
	var rec record
	if len(key) <= 8 || json.Unmarshal(value, &rec) != nil {
		return record{}, false
	}
	return rec, rec.T > 0 && uint64(rec.T) == binary.BigEndian.Uint64(key[:8]) && rec.AuthIndex == string(key[8:])
}

// UnmarshalJSON rejects a missing or null counter instead of turning it into
// a full allowance. A real zero and spending above 100% are both valid.
func (w *Window) UnmarshalJSON(data []byte) error {
	type plain Window
	var raw struct {
		plain
		Used *float64 `json:"used_percent"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Used == nil || *raw.Used < 0 {
		return errEmptyPayload
	}
	*w = Window(raw.plain)
	w.UsedPercent = *raw.Used
	return nil
}

// readHistory reads samples and the optional full-window digest from the same
// snapshot. A concurrent poll or prune must not change the digest mid-response.
func (s *Store) readHistory(since, until, window int64, limit int, hidden func(string) bool, fn func(record)) (digest *Digest, err error) {
	defer catchDamage(&err)()
	err = s.db.View(func(tx *bbolt.Tx) error {
		c := tx.Bucket(samplesBucket).Cursor()
		untilKey := timeKey(until)
		for k, v := c.Seek(timeKey(since)); k != nil && bytes.Compare(k[:min(8, len(k))], untilKey) <= 0; k, v = c.Next() {
			if rec, ok := decodeRecord(k, v); ok && !hidden(rec.AuthIndex) {
				fn(rec)
			}
		}
		if window > 0 {
			digest = windowDigest(c, window, until, limit, hidden)
		}
		return nil
	})
	return digest, err
}

// windowDigest summarizes sample identities from keys alone. A full read
// thins out accounts over the limit, so no digest is available then.
func windowDigest(c *bbolt.Cursor, since, until int64, limit int, hidden func(string) bool) *Digest {
	hash := fnv.New32a()
	perAccount := make(map[string]int)
	total := 0
	line := make([]byte, 0, 64)
	for k, _ := c.Seek(timeKey(since)); len(k) >= 8; k, _ = c.Next() {
		t := int64(binary.BigEndian.Uint64(k[:8]))
		if t > until {
			break
		}
		authIndex := string(k[8:])
		if hidden(authIndex) {
			continue
		}
		perAccount[authIndex]++
		if perAccount[authIndex] > limit {
			return nil
		}
		total++
		line = append(append(strconv.AppendInt(line[:0], t, 10), authIndex...), '\n')
		// hash.Hash documents that Write never returns an error.
		_, _ = hash.Write(line)
	}
	return &Digest{Samples: total, Hash: hash.Sum32()}
}

// lastTime returns the newest sample timestamp, or 0 when empty.
func (s *Store) lastTime() int64 {
	var last int64
	_ = s.db.View(func(tx *bbolt.Tx) error {
		k, _ := tx.Bucket(samplesBucket).Cursor().Last()
		if len(k) >= 8 {
			last = int64(binary.BigEndian.Uint64(k[:8]))
		}
		return nil
	})
	return last
}

// latestPlans returns the newest non-empty plan per auth index, looking at no
// more than maxRecords of the most recent samples.
func (s *Store) latestPlans(maxRecords int) map[string]string {
	plans := make(map[string]string)
	_ = s.db.View(func(tx *bbolt.Tx) error {
		c := tx.Bucket(samplesBucket).Cursor()
		seen := 0
		for k, v := c.Last(); k != nil && seen < maxRecords; k, v = c.Prev() {
			seen++
			rec, ok := decodeRecord(k, v)
			if !ok || rec.Plan == "" {
				continue
			}
			if _, known := plans[rec.AuthIndex]; !known {
				plans[rec.AuthIndex] = rec.Plan
			}
		}
		return nil
	})
	return plans
}

func (s *Store) putMistralCustomers(customers map[string]string) error {
	if len(customers) == 0 {
		return nil
	}
	return s.db.Update(func(tx *bbolt.Tx) error {
		bucket, errCreate := tx.CreateBucketIfNotExists(mistralCustomersBucket)
		if errCreate != nil {
			return errCreate
		}
		for index, customer := range customers {
			key := []byte(index)
			if string(bucket.Get(key)) == customer {
				continue
			}
			if errPut := bucket.Put(key, []byte(customer)); errPut != nil {
				return errPut
			}
		}
		return nil
	})
}

func (s *Store) mistralCustomers() (map[string]string, error) {
	customers := make(map[string]string)
	errView := s.db.View(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(mistralCustomersBucket)
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(index, customer []byte) error {
			customers[string(index)] = string(customer)
			return nil
		})
	})
	return customers, errView
}

// prune deletes samples older than before (unix ms) and returns the count.
func (s *Store) prune(before int64) (deleted int, err error) {
	defer catchDamage(&err)()
	limit := timeKey(before)
	errUpdate := s.db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(samplesBucket)
		// Collect first: deleting through the cursor while iterating skips keys.
		var keys [][]byte
		c := bucket.Cursor()
		for k, _ := c.First(); k != nil && bytes.Compare(k[:min(8, len(k))], limit) < 0; k, _ = c.Next() {
			keys = append(keys, append([]byte(nil), k...))
		}
		for _, k := range keys {
			if errDelete := bucket.Delete(k); errDelete != nil {
				return errDelete
			}
		}
		deleted = len(keys)
		return nil
	})
	if errUpdate != nil {
		return 0, errUpdate
	}
	return deleted, nil
}
