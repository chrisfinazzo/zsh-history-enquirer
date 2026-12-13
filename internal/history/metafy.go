package history

import "bytes"

const (
	// metaByte and metaMask match Zsh's Metafication scheme in Src/zsh.h and
	// Src/utils.c (Meta = 0x83, XOR mask = 0x20).
	metaByte = 0x83
	metaMask = 0x20
)

// Unmetafy decodes Zsh Metafied byte streams prior to UTF-8 decoding.
// When no Meta (0x83) marker is present, raw is returned without copying.
// A stray trailing 0x83 byte at EOF is preserved tolerantly.
func Unmetafy(raw []byte) []byte {
	first := bytes.IndexByte(raw, metaByte)
	if first < 0 {
		return raw
	}

	out := make([]byte, 0, len(raw))
	out = append(out, raw[:first]...)

	for i := first; i < len(raw); {
		if raw[i] == metaByte {
			if i+1 < len(raw) {
				out = append(out, raw[i+1]^metaMask)
				i += 2
				continue
			}
			// Preserve an unpaired trailing Meta byte so truncation never panics.
			out = append(out, metaByte)
			i++
			continue
		}

		next := bytes.IndexByte(raw[i:], metaByte)
		if next < 0 {
			out = append(out, raw[i:]...)
			break
		}
		out = append(out, raw[i:i+next]...)
		i += next
	}

	return out
}
