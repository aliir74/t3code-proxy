package auth

import "sync"

// MetadataMu coordinates Claude profile and device updates with SDK reads of
// the same metadata map. Auth values can be copied, so a lock on Auth itself
// would not protect the shared map. Never acquire this lock recursively.
var MetadataMu sync.RWMutex
