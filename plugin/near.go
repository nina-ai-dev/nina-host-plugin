package plugin

import (
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

// The owner's phone near (nina-live docs/design/near-phone.md; the maintainer, 2026-12-07): a Nina Pocket paired
// with this place is its owner's. Pairing gives the phone a key (a QR code on her Settings card); the phone
// advertises the first 8 bytes of HMAC-SHA256(key, "nina-near:1:<place>:<unix/300>"); the machine hears it (her near
// facility, which gives this plugin only those advertisements) and this plugin matches it with its keys, then tells
// her world {"kind":"near","value":"<rssi>","ref":"<the phone's name>"}. What it approves is her rules' decision.
//
// No phone paired: it does not ask her to scan (the machine does not listen for anybody). A key is never shown again
// after its pairing, never logged, never told.

const (
	MaxPhones      = 8                // phones paired with one place
	NearEvery      = 10 * time.Second // between sightings asked of her (her world forgets a phone in about a minute)
	DefaultNearDBm = -75              // close enough: the office Pi heard the far side of the room near -80
	nearWindow     = 300              // seconds of one code
	maxSightings   = 32
)

// Phone is one paired phone: its name, its key, when it was last heard and how strongly.
type Phone struct {
	Name string
	key  [16]byte
	Seen time.Time
	RSSI int
}

type nearState struct {
	place    string // this place's id in the pairing ([a-z0-9-]{1,32})
	dbm      int    // the weakest RSSI that is near
	phones   [MaxPhones]Phone
	np       int
	due      time.Time
	pairing  string // the pairing being shown ("" none): its text, until the person closes it
	refused  string // the facility's last refusal, logged once
	codes    [MaxPhones][3][8]byte
	codesFor int64 // the window the codes are made for (-1 none)
}

// Phones are the paired phones.
func (p *Plugin) Phones() []Phone { return p.near.phones[:p.near.np] }

// Place is this place's id in its pairings.
func (p *Plugin) Place() string { return p.near.place }

func validPlace(s string) bool {
	if len(s) == 0 || len(s) > 32 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// startNear reads its part of the settings: place, near_dbm, phones [{name, key}].
func (p *Plugin) startNear(b []byte) {
	n := &p.near
	n.place, n.dbm, n.np, n.codesFor = "nina", DefaultNearDBm, 0, -1
	if v := value(p.H, b, "place"); validPlace(string(v)) {
		n.place = string(v)
	}
	if v, ok := number(p.H, b, "near_dbm"); ok && v <= -20 && v >= -110 {
		n.dbm = int(v)
	}
	for i := range min(count(p.H, b, "phones#"), MaxPhones) {
		at := "phones." + strconv.Itoa(i) + "."
		name := string(value(p.H, b, at+"name"))
		key, err := base64.RawURLEncoding.DecodeString(string(value(p.H, b, at+"key")))
		if name == "" || err != nil || len(key) != 16 {
			p.H.Log("a paired phone's setting is not readable: left out")
			continue
		}
		n.phones[n.np] = Phone{Name: name}
		copy(n.phones[n.np].key[:], key)
		n.np++
	}
}

// saveNear appends its part of the settings.
func (p *Plugin) saveNear(b []byte) []byte {
	n := &p.near
	b = quote(append(b, `,"place":`...), n.place)
	b = strconv.AppendInt(append(b, `,"near_dbm":`...), int64(n.dbm), 10)
	b = append(b, `,"phones":[`...)
	for i := range n.np {
		if i > 0 {
			b = append(b, ',')
		}
		b = quote(append(b, `{"name":`...), n.phones[i].Name)
		b = quote(append(b, `,"key":`...), base64.RawURLEncoding.EncodeToString(n.phones[i].key[:]))
		b = append(b, '}')
	}
	return append(b, ']')
}

// Code: the code a phone with KEY advertises for PLACE in the window of AT (the doc's formula).
func Code(key []byte, place string, at time.Time) [8]byte {
	return code(key, place, at.Unix()/nearWindow)
}

func code(key []byte, place string, window int64) (c [8]byte) {
	sum := hmacSHA256(key, []byte("nina-near:1:"+place+":"+strconv.FormatInt(window, 10)))
	copy(c[:], sum[:])
	return c
}

// nearTick: every NearEvery, the sightings asked of her and matched with its phones; each phone heard close enough
// told to her world.
func (p *Plugin) nearTick(now time.Time) {
	n := &p.near
	if n.np == 0 || now.Before(n.due) {
		return
	}
	n.due = now.Add(NearEvery)
	k, err := p.H.Near(answerBuf[:])
	if err != nil {
		if r := err.Error(); r != n.refused {
			n.refused = r
			p.H.Log("the owner's phone: " + r)
		}
		return
	}
	doc := answerBuf[:k]
	if why := value(p.H, doc, "error"); len(why) > 0 {
		if r := string(why); r != n.refused {
			n.refused = r
			p.H.Log("the owner's phone: " + r)
		}
	} else if n.refused != "" {
		n.refused = ""
		p.H.Log("the owner's phone: the machine listens again")
	}
	if w := now.Unix() / nearWindow; w != n.codesFor { // the codes of the windows around now, made once a window
		for i := range n.np {
			for j := range 3 {
				n.codes[i][j] = code(n.phones[i].key[:], n.place, w-1+int64(j))
			}
		}
		n.codesFor = w
	}
	var heard [8]byte
	for i := range min(count(p.H, doc, "sightings#"), maxSightings) {
		at := "sightings." + strconv.Itoa(i) + "."
		rssi, ok := number(p.H, doc, at+"rssi")
		if !ok || int(rssi) < n.dbm || int(rssi) == 0 {
			continue
		}
		if age, ok := number(p.H, doc, at+"age"); ok && age > NearEvery.Seconds()+5 {
			continue // heard before the last ask: told then
		}
		c := value(p.H, doc, at+"code")
		if len(c) < 16 {
			continue
		}
		if !unhex(heard[:], c[:16]) {
			continue
		}
		for j := range n.np {
			if !n.matches(j, heard) {
				continue
			}
			n.phones[j].Seen, n.phones[j].RSSI = now, int(rssi)
			b := append(tellBuf[:0], `{"event":{"kind":"near","value":"`...)
			b = strconv.AppendInt(b, int64(rssi), 10)
			b = quote(append(b, `","ref":`...), n.phones[j].Name)
			if err := p.H.Tell("home_event", append(b, "}}"...)); err != nil {
				if r := err.Error(); r != p.told {
					p.told = r
					p.H.Log("her world did not take the owner's phone: " + r)
				}
			}
		}
	}
}

func (n *nearState) matches(phone int, heard [8]byte) bool {
	for j := range 3 {
		if equal8(n.codes[phone][j], heard) {
			return true
		}
	}
	return false
}

// Pair: a new phone NAME paired with this place; the pairing text its QR code carries (shown once).
func (p *Plugin) Pair(name string) (string, error) {
	n := &p.near
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 40 || strings.ContainsAny(name, "\"\\\n") {
		return "", errors.New("a name for the phone, up to 40 characters")
	}
	for i := range n.np {
		if n.phones[i].Name == name {
			return "", errors.New("a phone is already paired as " + strconv.Quote(name) + ": remove it first")
		}
	}
	if n.np == MaxPhones {
		return "", errors.New("8 phones are paired already: remove one first")
	}
	var key [16]byte
	if err := randomKey(key[:]); err != nil {
		return "", errors.New("no random key: " + err.Error())
	}
	n.phones[n.np] = Phone{Name: name, key: key}
	n.np++
	n.codesFor = -1
	if err := p.save(); err != nil {
		n.np--
		return "", err
	}
	n.pairing = "nina-pair:1:" + n.place + ":" + base64.RawURLEncoding.EncodeToString(key[:])
	n.due = time.Time{}
	p.pairingEvent()
	return n.pairing, nil
}

// Unpair: the phone NAME is no longer this place's owner's.
func (p *Plugin) Unpair(name string) error {
	n := &p.near
	for i := range n.np {
		if n.phones[i].Name != name {
			continue
		}
		was := n.phones
		copy(n.phones[i:], n.phones[i+1:n.np])
		n.np--
		n.phones[n.np] = Phone{}
		n.codesFor = -1
		if err := p.save(); err != nil {
			n.phones, n.np = was, n.np+1
			return err
		}
		return nil
	}
	return errors.New("no phone paired as " + strconv.Quote(name))
}

// nearState appends its card's part of the state: place, near_dbm, phones [{name, seen (unix, 0 never), rssi}],
// pairing (the text being shown, "" none).
func (p *Plugin) nearCard(b []byte) []byte {
	n := &p.near
	b = quote(append(b, `,"place":`...), n.place)
	b = strconv.AppendInt(append(b, `,"near_dbm":`...), int64(n.dbm), 10)
	b = append(b, `,"phones":[`...)
	for i := range n.np {
		if i > 0 {
			b = append(b, ',')
		}
		ph := &n.phones[i]
		b = quote(append(b, `{"name":`...), ph.Name)
		var seen int64
		if !ph.Seen.IsZero() {
			seen = ph.Seen.Unix()
		}
		b = strconv.AppendInt(append(b, `,"seen":`...), seen, 10)
		b = strconv.AppendInt(append(b, `,"rssi":`...), int64(ph.RSSI), 10)
		b = append(b, '}')
	}
	b = append(b, ']')
	b = strconv.AppendBool(append(b, `,"pairing":`...), n.pairing != "") // its text and QR only in host_pairing
	if n.refused != "" && n.np > 0 {
		b = quote(append(b, `,"near_error":`...), n.refused)
	}
	return b
}

// nearUI: its card's calls for pairing. /ui/pair {name}: a new phone, the pairing shown; /ui/paired: the pairing
// no longer shown; /ui/unpair {name}; /ui/near {place, near_dbm}.
func (p *Plugin) nearUI(path string, body []byte) (int, []byte, bool) {
	n := &p.near
	switch path {
	case "/ui/pair":
		if _, err := p.Pair(string(value(p.H, body, "name"))); err != nil {
			return 400, []byte(err.Error()), true
		}
	case "/ui/paired":
		n.pairing = ""
		p.pairingEvent()
	case "/ui/unpair":
		if err := p.Unpair(string(value(p.H, body, "name"))); err != nil {
			return 400, []byte(err.Error()), true
		}
	case "/ui/near":
		place, dbm := n.place, n.dbm
		if v := value(p.H, body, "place"); len(v) > 0 {
			if !validPlace(string(v)) {
				return 400, []byte("the place's id: lower-case letters, digits and -, up to 32"), true
			}
			if string(v) != n.place && n.np > 0 {
				return 400, []byte("the place's id is in every paired phone's code: remove the phones first"), true
			}
			place = string(v)
		}
		if v := value(p.H, body, "near_dbm"); len(v) > 0 {
			d, err := strconv.Atoi(strings.TrimSpace(string(v)))
			if err != nil || d > -20 || d < -110 {
				return 400, []byte("near: an RSSI from -110 to -20 dBm"), true
			}
			dbm = d
		}
		wasPlace, wasDBm := n.place, n.dbm
		n.place, n.dbm = place, dbm
		if err := p.save(); err != nil {
			n.place, n.dbm = wasPlace, wasDBm
			return 500, []byte(err.Error()), true
		}
	default:
		return 0, nil, false
	}
	p.event()
	return 200, nil, true
}

// pairingEvent: the pairing being shown to her screens, its QR code and text (host_pairing, {} when closed). Only
// then: the key is on her screen while the phone reads it, never in its state or its log.
func (p *Plugin) pairingEvent() {
	b := append(pairBuf[:0], `{"kind":"host_pairing","data":{`...)
	if t := p.near.pairing; t != "" {
		b = quote(append(b, `"text":`...), t)
		if n, err := p.H.QR(t, qrBuf[:]); err == nil {
			b = append(b, `,"qr":"`...)
			b = append(b, qrBuf[:n]...) // a data URL: no character to escape
			b = append(b, '"')
		} else {
			p.H.Log("its pairing's QR code: " + err.Error() + " (the text is shown)")
		}
	}
	if err := p.H.Tell("plugin_event", append(b, "}}"...)); err != nil {
		p.H.Log("her screens did not take the pairing: " + err.Error())
	}
}

// unhex reads 2*len(dst) hex digits into dst. encoding/hex is not used: it brings fmt into the module (CI's check).
func unhex(dst, src []byte) bool {
	if len(src) < 2*len(dst) {
		return false
	}
	for i := range dst {
		hi, ok1 := nibble(src[2*i])
		lo, ok2 := nibble(src[2*i+1])
		if !ok1 || !ok2 {
			return false
		}
		dst[i] = hi<<4 | lo
	}
	return true
}

func nibble(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
