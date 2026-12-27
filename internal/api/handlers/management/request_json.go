package management

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// Read through EOF before acting on a management command. A single Decode
// accepts trailing values and may never see a chunked body's size error.
func decodeManagementCommand(r *http.Request, command any) error {
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(command); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err != nil {
			return err
		}
		return errors.New("unexpected data after management command")
	}
	return nil
}
