package plugin

import (
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

// keyOf: the key a pairing text carries.
func keyOf(t *testing.T, pairing string) []byte {
	t.Helper()
	parts := strings.Split(pairing, ":")
	if len(parts) != 4 || parts[0] != "nina-pair" || parts[1] != "1" {
		t.Fatalf("pairing text %q", pairing)
	}
	k, err := base64.RawURLEncoding.DecodeString(parts[3])
	if err != nil || len(k) != 16 {
		t.Fatalf("pairing key %q: %v", parts[3], err)
	}
	return k
}

func nearTold(h *fake) (out []string) {
	for _, s := range h.told {
		if strings.Contains(s, `"kind":"near"`) {
			out = append(out, strings.TrimPrefix(s, "home_event "))
		}
	}
	return out
}

// No phone paired: the machine is not asked to listen. A phone paired: its key kept (not shown again), its code
// heard close enough told to her world under its name; a stranger's code, a weak one and an old one are not.
func TestAPairedPhoneHeardNearIsToldToHerWorld(t *testing.T) {
	h := &fake{answer: `{"celsius":50,"zones":[{"name":"cpu-thermal","celsius":50}]}`}
	p := started(t, h)
	p.Tick(t0)
	p.Tick(t0.Add(time.Minute))
	if h.nears != 0 {
		t.Fatal("the machine listens with no phone paired")
	}
	pairing, err := p.Pair("Ana's phone")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pairing, "nina-pair:1:nina:") {
		t.Fatalf("pairing %q", pairing)
	}
	key := keyOf(t, pairing)
	if !strings.Contains(string(h.config), `"name":"Ana's phone"`) {
		t.Fatalf("the phone is not kept in its settings: %s", h.config)
	}
	for _, l := range h.logged {
		if strings.Contains(l, pairing[len(pairing)-22:]) {
			t.Fatal("the key was logged")
		}
	}
	now := t0.Add(2 * time.Minute)
	c := Code(key, "nina", now)
	stranger := Code([]byte("0123456789abcdef"), "nina", now)
	h.near = `{"sightings":[` +
		`{"code":"` + hex.EncodeToString(stranger[:]) + `","rssi":-50,"age":1},` +
		`{"code":"` + hex.EncodeToString(c[:]) + `","rssi":-62,"age":2}]}`
	h.clock = now
	p.Tick(now)
	got := nearTold(h)
	if len(got) != 1 || got[0] != `{"event":{"kind":"near","value":"-62","ref":"Ana's phone"}}` {
		t.Fatalf("told %v", got)
	}
	if ph := p.Phones()[0]; ph.RSSI != -62 || !ph.Seen.Equal(now) {
		t.Fatalf("phone %+v", ph)
	}
	// the window before (a phone's clock a little behind) is its code too; too weak or too old is not near
	prev := Code(key, "nina", now.Add(-5*time.Minute))
	for _, s := range []string{
		`{"sightings":[{"code":"` + hex.EncodeToString(prev[:]) + `","rssi":-70,"age":1}]}`,
		`{"sightings":[{"code":"` + hex.EncodeToString(c[:]) + `","rssi":-90,"age":1}]}`,
		`{"sightings":[{"code":"` + hex.EncodeToString(c[:]) + `","rssi":-60,"age":60}]}`,
	} {
		h.near = s
		now = now.Add(NearEvery)
		p.Tick(now)
	}
	if got := nearTold(h); len(got) != 2 || !strings.Contains(got[1], `"value":"-70"`) {
		t.Fatalf("told %v", got)
	}
	// started again from its settings: the same phone, the same key
	q := started(t, &fake{config: h.config})
	if len(q.Phones()) != 1 || q.Phones()[0].Name != "Ana's phone" || q.Phones()[0].key != p.Phones()[0].key {
		t.Fatalf("after a restart: %+v", q.Phones())
	}
	// its card: the phone and when it was heard, never its key; the pairing (its QR code) told once to her screens
	enc := base64.RawURLEncoding.EncodeToString(key)
	if st := string(p.State()); !strings.Contains(st, `"name":"Ana's phone"`) || !strings.Contains(st, `"pairing":true`) || strings.Contains(st, enc) {
		t.Fatalf("state %s", st)
	}
	shown := 0
	for _, s := range h.told {
		if strings.Contains(s, `"host_pairing"`) && strings.Contains(s, enc) && strings.Contains(s, `"qr":"data:image/png`) {
			shown++
		}
	}
	if shown != 1 {
		t.Fatalf("the pairing shown %d times: %v", shown, h.told)
	}
	if code, _ := p.UI("POST", "/ui/paired", nil); code != 200 || !strings.Contains(string(p.State()), `"pairing":false`) {
		t.Fatalf("the pairing is still open: %s", p.State())
	}
	if last := h.told[len(h.told)-2]; !strings.Contains(last, `"host_pairing","data":{}`) {
		t.Fatalf("the pairing's close was not told to her screens: %v", h.told[len(h.told)-3:])
	}
	if code, body := p.UI("POST", "/ui/near", []byte(`{"place":"studio"}`)); code != 400 {
		t.Fatalf("the place changed under a paired phone: %d %s", code, body)
	}
	if code, body := p.UI("POST", "/ui/unpair", []byte(`{"name":"Ana's phone"}`)); code != 200 || len(p.Phones()) != 0 {
		t.Fatalf("unpair: %d %s", code, body)
	}
	if strings.Contains(string(h.config), "Ana") {
		t.Fatalf("an unpaired phone stays in its settings: %s", h.config)
	}
}

// The code is the doc's (nina-live docs/design/near-phone.md): HMAC-SHA256(key, "nina-near:1:<place>:<unix/300>"),
// its first 8 bytes; claudia's phone side was checked against the same formula.
func TestTheCodeIsTheDocsFormula(t *testing.T) {
	key := []byte("0123456789abcdef")
	at := time.Unix(1_800_000_123, 0)
	c := Code(key, "office", at)
	// python3 -c 'import hmac,hashlib;print(hmac.new(b"0123456789abcdef",b"nina-near:1:office:6000000",hashlib.sha256).hexdigest()[:16])'
	const want = "177073f0d8a1a9f5"
	if got := hex.EncodeToString(c[:]); got != want {
		t.Fatalf("code %s, want %s", got, want)
	}
	if Code(key, "office", at.Add(time.Minute)) != c || Code(key, "office", at.Add(5*time.Minute)) == c {
		t.Fatal("not one code per five minutes")
	}
}
