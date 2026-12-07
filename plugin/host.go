package plugin

import (
	"strconv"
	"time"
)

// Host is what Nina gives the plugin (nina-live wasmplug/ABI.md): her JSON, the machine she runs on (its host
// facility), telling her, its settings, her log. The module's is her imports (cmd/nina-host); a test's is a fake.
type Host interface {
	// JSON: the value at path in doc (a string unquoted, else its JSON; path# a count), into out.
	JSON(doc []byte, path string, out []byte) (int, error)
	// Machine: a question about the machine she runs on (host facility): "temperature" →
	// {"celsius": the warmest, "zones": [{"name", "celsius"}]}; refused (an error, her reason) where it shows none.
	Machine(query string, out []byte) (int, error)
	// Near: the paired phones' advertisements the machine heard (near facility): {"sightings": [{"code", "rssi",
	// "age"}], "error": why it does not scan}; nothing of anybody else's.
	Near(out []byte) (int, error)
	// QR: a QR code of text, as a PNG data URL (qr facility).
	QR(text string, out []byte) (int, error)
	Tell(action string, arg []byte) error
	ConfigGet(out []byte) (int, error)
	ConfigSet(b []byte) error
	Log(line string)
	Now() time.Time
}

// buffers made once: the facility's answer, a value read from a JSON document, what it tells her, its settings
var (
	answerBuf [16 << 10]byte
	valueBuf  [1 << 10]byte
	tellBuf   [8 << 10]byte
	cfgBuf    [1 << 10]byte
	pairBuf   [12 << 10]byte // a pairing told once: its QR code and text
	qrBuf     [10 << 10]byte // its QR code, a PNG data URL
)

// value is the value at path in doc (nil when missing): a view of valueBuf, valid until the next value.
func value(h Host, doc []byte, path string) []byte {
	n, err := h.JSON(doc, path, valueBuf[:])
	if err != nil {
		return nil
	}
	return valueBuf[:n]
}

// number is the number at path (a JSON number, or a string of one).
func number(h Host, doc []byte, path string) (float64, bool) {
	v := value(h, doc, path)
	if len(v) == 0 {
		return 0, false
	}
	f, err := strconv.ParseFloat(string(v), 64)
	return f, err == nil
}

// count is how many members the array or object at path has (0 when missing).
func count(h Host, doc []byte, path string) int {
	n, _ := strconv.Atoi(string(value(h, doc, path)))
	return n
}

// quote appends s as a JSON string.
func quote(b []byte, s string) []byte {
	const hexd = "0123456789abcdef"
	b = append(b, '"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '"' || c == '\\':
			b = append(b, '\\', c)
		case c == '\n':
			b = append(b, '\\', 'n')
		case c == '\t':
			b = append(b, '\\', 't')
		case c == '\r':
			b = append(b, '\\', 'r')
		case c < 0x20:
			b = append(b, '\\', 'u', '0', '0', hexd[c>>4], hexd[c&15])
		default:
			b = append(b, c)
		}
	}
	return append(b, '"')
}

// tenth appends v with one decimal ("64.1").
func tenth(b []byte, v float64) []byte { return strconv.AppendFloat(b, v, 'f', 1, 64) }

// plain appends v as short as it is ("75", "72.5").
func plain(b []byte, v float64) []byte { return strconv.AppendFloat(b, v, 'f', -1, 64) }
