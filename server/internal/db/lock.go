package db

import "errors"

// ErrLocked means another process holds the data folder.
var ErrLocked = errors.New("another KeptBox is running on this data folder")
