package history

// Entry represents a single deduplicated Zsh history record.
type Entry struct {
	Command   string
	Timestamp int64
	Duration  int64
}

// Loader reads and parses history entries from a storage path.
type Loader interface {
	Load(path string) ([]Entry, error)
}
