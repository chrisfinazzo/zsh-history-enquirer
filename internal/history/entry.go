package history

// Entry represents a single deduplicated Zsh history record.
type Entry struct {
	Command   string
	Timestamp int64
	Duration  int64
}

// Loader reads and parses history entries from a storage path.
// When mustExist is false, a missing file (os.ErrNotExist) yields nil, nil;
// when mustExist is true, a missing file returns a wrapped error.
type Loader interface {
	Load(path string, mustExist bool) ([]Entry, error)
}
