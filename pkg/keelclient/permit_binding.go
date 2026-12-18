package keelclient

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// SupportedBindingVersions lists the Permit binding versions this client
// reads: v1 to v10. v10 adds the signed decision_context block
// (keel-permit permit-decision-context-v2). Any other version is refused.
var SupportedBindingVersions = []string{"v1", "v2", "v3", "v4", "v5", "v6", "v7", "v8", "v9", "v10"}

// ErrBindingInvalid is returned when a signed binding does not verify.
var ErrBindingInvalid = errors.New("keelclient: Permit binding does not verify")

// IsSupportedBindingVersion reports whether version is one of
// SupportedBindingVersions.
func IsSupportedBindingVersion(version string) bool {
	for _, v := range SupportedBindingVersions {
		if v == version {
			return true
		}
	}
	return false
}

// BindingPayload is a Permit's canonical binding payload, kept as the exact
// bytes Keel sent. The generated models decode canonical_binding_payload into
// map[string]interface{}, and marshalling that map again escapes HTML
// characters and reformats numbers, which changes the signed bytes; the
// generated structs also drop members the spec does not list. Read the
// payload from the response Body with ParseSignedBinding or
// ParseBindingPayload instead, and keep Raw for storage or forwarding.
type BindingPayload struct {
	raw     json.RawMessage
	version string
	context json.RawMessage
}

// ParseBindingPayload reads a canonical binding payload object. Every field
// is kept, including ones this client does not know.
func ParseBindingPayload(raw []byte) (*BindingPayload, error) {
	value, err := decodeStrict(raw)
	if err != nil {
		return nil, fmt.Errorf("keelclient: binding payload: %w", err)
	}
	object, ok := value.(jsonObject)
	if !ok {
		return nil, errors.New("keelclient: binding payload is not a JSON object")
	}
	payload := &BindingPayload{raw: append(json.RawMessage(nil), bytes.TrimSpace(raw)...)}
	if v, ok := object.get("binding_version"); ok {
		s, isString := v.(string)
		if !isString {
			return nil, errors.New("keelclient: binding payload binding_version is not a string")
		}
		payload.version = s
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err == nil {
		if ctx, ok := fields["decision_context"]; ok && string(bytes.TrimSpace(ctx)) != "null" {
			payload.context = ctx
		}
	}
	return payload, nil
}

// Raw returns a copy of the payload bytes exactly as received.
func (p *BindingPayload) Raw() json.RawMessage {
	return append(json.RawMessage(nil), p.raw...)
}

// Version returns the payload's binding_version, or "" when it has none.
func (p *BindingPayload) Version() string { return p.version }

// DecisionContext returns the signed decision_context block (binding v10),
// byte for byte, and whether the payload has one.
func (p *BindingPayload) DecisionContext() (json.RawMessage, bool) {
	if p.context == nil {
		return nil, false
	}
	return append(json.RawMessage(nil), p.context...), true
}

// CanonicalBytes returns the bytes Keel hashes and signs: RFC 8785 for v5 and
// later, and for v1 to v4 Keel's legacy profile (sorted keys, no spaces,
// UTF-8 unescaped, numbers as sent). An unsupported version is an error.
func (p *BindingPayload) CanonicalBytes() ([]byte, error) {
	if !IsSupportedBindingVersion(p.version) {
		return nil, fmt.Errorf("keelclient: unsupported binding version %q", p.version)
	}
	value, err := decodeStrict(p.raw)
	if err != nil {
		return nil, err
	}
	legacy := p.version == "v1" || p.version == "v2" || p.version == "v3" || p.version == "v4"
	var buf bytes.Buffer
	if err := writeCanonical(&buf, value, legacy); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CanonicalHash returns the lowercase hex SHA-256 of CanonicalBytes.
func (p *BindingPayload) CanonicalHash() (string, error) {
	canonical, err := p.CanonicalBytes()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}

// SignedBinding is a Permit's binding as Keel returns it: version, key,
// canonical hash, signature and the payload they cover.
type SignedBinding struct {
	BindingVersion       string
	BindingKeyID         string
	BindingCanonicalHash string
	BindingSignature     string
	Payload              *BindingPayload
}

// ParseSignedBinding reads binding_version, binding_key_id,
// binding_canonical_hash, binding_signature and canonical_binding_payload
// from a response body, such as an action Permit issue response. The payload
// keeps its exact bytes.
func ParseSignedBinding(body []byte) (*SignedBinding, error) {
	var fields struct {
		BindingVersion       *string         `json:"binding_version"`
		BindingKeyID         *string         `json:"binding_key_id"`
		BindingCanonicalHash *string         `json:"binding_canonical_hash"`
		BindingSignature     *string         `json:"binding_signature"`
		Payload              json.RawMessage `json:"canonical_binding_payload"`
	}
	if err := json.Unmarshal(body, &fields); err != nil {
		return nil, fmt.Errorf("keelclient: signed binding: %w", err)
	}
	if fields.BindingVersion == nil || fields.BindingKeyID == nil || fields.BindingCanonicalHash == nil ||
		fields.BindingSignature == nil || len(fields.Payload) == 0 || string(fields.Payload) == "null" {
		return nil, errors.New("keelclient: response has no signed binding")
	}
	payload, err := ParseBindingPayload(fields.Payload)
	if err != nil {
		return nil, err
	}
	return &SignedBinding{
		BindingVersion:       *fields.BindingVersion,
		BindingKeyID:         *fields.BindingKeyID,
		BindingCanonicalHash: *fields.BindingCanonicalHash,
		BindingSignature:     *fields.BindingSignature,
		Payload:              payload,
	}, nil
}

// Verify checks that the binding is a supported version, that the payload
// names the same version and key, that its canonical bytes hash to
// BindingCanonicalHash, and that BindingSignature is publicKey's Ed25519
// signature over that hex hash. Choosing publicKey for BindingKeyID is the
// caller's trust decision. A binding that verifies can still be a refusal or
// an offline record: use AuthorizesOnline before acting on it.
func (b *SignedBinding) Verify(publicKey ed25519.PublicKey) error {
	if !IsSupportedBindingVersion(b.BindingVersion) {
		return fmt.Errorf("%w: unsupported binding version %q", ErrBindingInvalid, b.BindingVersion)
	}
	if b.Payload == nil || b.Payload.Version() != b.BindingVersion {
		return fmt.Errorf("%w: payload binding_version does not match %q", ErrBindingInvalid, b.BindingVersion)
	}
	var keyID struct {
		BindingKeyID *string `json:"binding_key_id"`
	}
	if err := json.Unmarshal(b.Payload.raw, &keyID); err != nil || keyID.BindingKeyID == nil || *keyID.BindingKeyID != b.BindingKeyID {
		return fmt.Errorf("%w: payload binding_key_id does not match %q", ErrBindingInvalid, b.BindingKeyID)
	}
	hash, err := b.Payload.CanonicalHash()
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBindingInvalid, err)
	}
	if hash != b.BindingCanonicalHash {
		return fmt.Errorf("%w: canonical hash mismatch", ErrBindingInvalid)
	}
	encoded, ok := strings.CutPrefix(b.BindingSignature, "ed25519:")
	if !ok {
		return fmt.Errorf("%w: signature is not ed25519", ErrBindingInvalid)
	}
	signature, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return fmt.Errorf("%w: signature is not base64", ErrBindingInvalid)
	}
	if len(publicKey) != ed25519.PublicKeySize || !ed25519.Verify(publicKey, []byte(hash), signature) {
		return fmt.Errorf("%w: signature does not match key %q", ErrBindingInvalid, b.BindingKeyID)
	}
	return nil
}

// SignedBinding reads the action Permit's binding from the response Body,
// keeping the payload's exact bytes.
func (r *CreateActionPermitV1SessionsSessionIdActionPermitsPostResponse) SignedBinding() (*SignedBinding, error) {
	return ParseSignedBinding(r.Body)
}

// jsonObject keeps member order and rejects duplicate names.
type jsonObject []jsonMember

type jsonMember struct {
	name  string
	value any
}

func (o jsonObject) get(name string) (any, bool) {
	for _, m := range o {
		if m.name == name {
			return m.value, true
		}
	}
	return nil, false
}

// decodeStrict decodes one JSON value, keeping numbers as written and
// rejecting duplicate member names and trailing data.
func decodeStrict(raw []byte) (any, error) {
	if !utf8.Valid(raw) {
		return nil, errors.New("JSON is not valid UTF-8")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	value, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data after JSON value")
	}
	return value, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			object := jsonObject{}
			seen := map[string]bool{}
			for dec.More() {
				nameTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				name := nameTok.(string)
				if seen[name] {
					return nil, fmt.Errorf("duplicate member %q", name)
				}
				seen[name] = true
				value, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				object = append(object, jsonMember{name, value})
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return object, nil
		case '[':
			array := []any{}
			for dec.More() {
				value, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				array = append(array, value)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			return array, nil
		}
		return nil, fmt.Errorf("unexpected delimiter %v", t)
	default:
		return tok, nil
	}
}

func writeCanonical(buf *bytes.Buffer, value any, legacy bool) error {
	switch v := value.(type) {
	case nil:
		buf.WriteString("null")
	case bool:
		buf.WriteString(strconv.FormatBool(v))
	case string:
		writeCanonicalString(buf, v)
	case json.Number:
		if legacy {
			buf.WriteString(v.String())
			return nil
		}
		f, err := strconv.ParseFloat(v.String(), 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return fmt.Errorf("number %s is outside RFC 8785", v)
		}
		buf.WriteString(es6Number(f))
	case []any:
		buf.WriteByte('[')
		for i, item := range v {
			if i > 0 {
				buf.WriteByte(',')
			}
			if err := writeCanonical(buf, item, legacy); err != nil {
				return err
			}
		}
		buf.WriteByte(']')
	case jsonObject:
		members := append(jsonObject(nil), v...)
		if legacy {
			// Python sort_keys: code point order, which is UTF-8 byte order.
			sort.Slice(members, func(i, j int) bool { return members[i].name < members[j].name })
		} else {
			sort.Slice(members, func(i, j int) bool { return utf16Less(members[i].name, members[j].name) })
		}
		buf.WriteByte('{')
		for i, m := range members {
			if i > 0 {
				buf.WriteByte(',')
			}
			writeCanonicalString(buf, m.name)
			buf.WriteByte(':')
			if err := writeCanonical(buf, m.value, legacy); err != nil {
				return err
			}
		}
		buf.WriteByte('}')
	default:
		return fmt.Errorf("unexpected JSON value %T", value)
	}
	return nil
}

// writeCanonicalString escapes as RFC 8785 and Python's json.dumps with
// ensure_ascii=False do: quote, backslash and control characters only.
func writeCanonicalString(buf *bytes.Buffer, s string) {
	const hexDigits = "0123456789abcdef"
	buf.WriteByte('"')
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			if c < 0x20 {
				buf.WriteString(`\u00`)
				buf.WriteByte(hexDigits[c>>4])
				buf.WriteByte(hexDigits[c&0xf])
			} else {
				buf.WriteByte(c)
			}
		}
	}
	buf.WriteByte('"')
}

func utf16Less(a, b string) bool {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return ua[i] < ub[i]
		}
	}
	return len(ua) < len(ub)
}

// es6Number formats f as ECMAScript Number.prototype.toString does, which
// RFC 8785 requires.
func es6Number(f float64) string {
	if f == 0 {
		return "0"
	}
	sign := ""
	if f < 0 {
		sign = "-"
		f = -f
	}
	// Shortest round-trip digits and exponent: f = 0.d1d2...dk × 10^n.
	sci := strconv.FormatFloat(f, 'e', -1, 64)
	mantissa, exp, _ := strings.Cut(sci, "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	e, _ := strconv.Atoi(exp)
	k, n := len(digits), e+1
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	out := digits[:1]
	if k > 1 {
		out += "." + digits[1:]
	}
	if n-1 >= 0 {
		return sign + out + "e+" + strconv.Itoa(n-1)
	}
	return sign + out + "e-" + strconv.Itoa(1-n)
}
