// SPDX-License-Identifier: AGPL-3.0-or-later

// The specification declares JSON types for every field. Live payloads do not
// always honour them, and two mismatches have already been observed:
//
//	field 0.sleepStartTimestampGMT is number, expected string
//	a field declared `integer` arrived as a decimal
//
// A strict Go struct turns either of those into "response did not match the
// documented schema" and discards the whole resource — one unreadable value
// costing an athlete a day of sleep, a week of HRV, or every activity in the
// window. The types below make the declared type a *hint*:
//
//   - a value that can be read is kept;
//   - null, empty, or unreadable becomes "not measured";
//   - nothing is ever invented.
//
// Structural mismatches (an object where an array was declared) still fail,
// because those genuinely mean the endpoint has changed.
package garmin

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"time"
)

// ------------------------------------------------------------------ Number

// Number is a JSON number decoded leniently.
type Number struct {
	V   float64
	Set bool
}

// UnmarshalJSON never returns an error: a value FitOS cannot read is a value it
// does not have, not a reason to discard the rest of the payload.
func (n *Number) UnmarshalJSON(b []byte) error {
	text := strings.TrimSpace(string(b))
	if text == "" || text == "null" {
		return nil
	}

	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return nil
		}
		text = strings.TrimSpace(s)
		if text == "" || text == "null" {
			return nil
		}
	}

	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return nil
	}
	n.V, n.Set = value, true
	return nil
}

// MarshalJSON keeps the type usable in tests and logs.
func (n Number) MarshalJSON() ([]byte, error) {
	if !n.Set {
		return []byte("null"), nil
	}
	return json.Marshal(n.V)
}

// Float returns the value, or nil when it was not measured.
func (n Number) Float() *float64 {
	if !n.Set {
		return nil
	}
	value := n.V
	return &value
}

// Int64 returns the value rounded to a whole number, or nil when not measured.
func (n Number) Int64() *int64 {
	if !n.Set {
		return nil
	}
	value := int64(math.Round(n.V))
	return &value
}

// Int32 returns the value as a small integer, or nil when not measured.
func (n Number) Int32() *int32 {
	if !n.Set {
		return nil
	}
	value := int32(math.Round(n.V))
	return &value
}

// Num is a helper for tests and call sites.
func Num(v float64) Number { return Number{V: v, Set: true} }

// ------------------------------------------------------------------ Text

// Text is a JSON string decoded leniently. A number or boolean that arrives
// where text was declared is kept in its literal form (a date such as
// `20261029` therefore stays readable) rather than failing the payload.
type Text struct {
	V   string
	Set bool
}

// UnmarshalJSON never returns an error.
func (t *Text) UnmarshalJSON(b []byte) error {
	text := strings.TrimSpace(string(b))
	if text == "" || text == "null" {
		return nil
	}

	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return nil
		}
		if s = strings.TrimSpace(s); s != "" && s != "null" {
			t.V, t.Set = s, true
		}
		return nil
	}

	t.V, t.Set = text, true
	return nil
}

// MarshalJSON mirrors the decoded value.
func (t Text) MarshalJSON() ([]byte, error) {
	if !t.Set {
		return []byte("null"), nil
	}
	return json.Marshal(t.V)
}

// String returns the text, or "" when absent.
func (t Text) String() string { return t.V }

// Ptr returns the text, or nil when absent.
func (t Text) Ptr() *string {
	if !t.Set {
		return nil
	}
	value := t.V
	return &value
}

// Txt builds a Text from a string (tests and call sites).
func Txt(s string) Text {
	if s == "" {
		return Text{}
	}
	return Text{V: s, Set: true}
}

// ------------------------------------------------------------------ Timestamp

// Timestamp is a Garmin time value decoded leniently: an ISO-ish string (the
// documented shape) or an epoch number, in seconds or milliseconds.
//
// `sleepStartTimestampGMT` is declared as `string` and was observed as a number
// on 2026-10-29, which is why this type exists.
type Timestamp struct {
	T       time.Time
	Set     bool
	Numeric bool
}

// UnmarshalJSON never returns an error.
func (ts *Timestamp) UnmarshalJSON(b []byte) error {
	text := strings.TrimSpace(string(b))
	if text == "" || text == "null" {
		return nil
	}

	if strings.HasPrefix(text, `"`) {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return nil
		}
		s = strings.TrimSpace(s)
		if s == "" || s == "null" {
			return nil
		}
		if parsed, ok := parseTimestampString(s); ok {
			ts.T, ts.Set, ts.Numeric = parsed, true, false
		}
		return nil
	}

	var n Number
	if err := json.Unmarshal(b, &n); err != nil || !n.Set {
		return nil
	}
	if parsed, ok := epochToTime(n.V); ok {
		ts.T, ts.Set, ts.Numeric = parsed, true, true
	}
	return nil
}

// MarshalJSON mirrors the decoded value.
func (ts Timestamp) MarshalJSON() ([]byte, error) {
	if !ts.Set {
		return []byte("null"), nil
	}
	return json.Marshal(ts.T.UTC().Format(time.RFC3339))
}

// Instant returns the value as a UTC instant, or nil when absent.
func (ts Timestamp) Instant() *time.Time {
	if !ts.Set {
		return nil
	}
	value := ts.T.UTC()
	return &value
}

// WallClock returns the parsed value as written, which is what a *local* time
// field means. It returns nil when the value arrived as an epoch number,
// because a number carries no wall clock of its own — the caller resolves it in
// the athlete's zone instead.
func (ts Timestamp) WallClock() *time.Time {
	if !ts.Set || ts.Numeric {
		return nil
	}
	value := ts.T
	return &value
}

// TS parses a string into a Timestamp using the same rules as the JSON decoder.
// It exists so call sites and tests read naturally.
func TS(raw string) Timestamp {
	if parsed, ok := parseTimestampString(strings.TrimSpace(raw)); ok {
		return Timestamp{T: parsed, Set: true}
	}
	return Timestamp{}
}

// TSFromMillis builds a numeric Timestamp from epoch milliseconds.
func TSFromMillis(ms int64) Timestamp {
	return Timestamp{T: time.UnixMilli(ms).UTC(), Set: true, Numeric: true}
}

// ------------------------------------------------------------------ parsing

// timestampLayouts covers the shapes Garmin sends. RFC 3339 is tried first, then
// the space-separated form used by the live API.
var timestampLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.000Z",
	"2006-01-02T15:04:05.000",
	"2006-01-02T15:04:05",
	"2006-01-02 15:04:05.000",
	"2006-01-02 15:04:05",
}

func parseTimestampString(raw string) (time.Time, bool) {
	if raw == "" {
		return time.Time{}, false
	}
	for _, layout := range timestampLayouts {
		if layout == time.RFC3339Nano || layout == time.RFC3339 {
			if t, err := time.Parse(layout, raw); err == nil {
				return t, true
			}
			continue
		}
		if t, err := time.ParseInLocation(layout, raw, time.UTC); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// epochToTime decides between seconds and milliseconds by magnitude: any value
// large enough to be milliseconds (>= 1e11, i.e. 1973) is read as milliseconds,
// which no plausible second-based timestamp could be (it would be the year 5138).
// Values outside 2000–2100 are rejected rather than stored as nonsense.
func epochToTime(v float64) (time.Time, bool) {
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return time.Time{}, false
	}

	var t time.Time
	if v >= 1e11 {
		t = time.UnixMilli(int64(v)).UTC()
	} else {
		t = time.Unix(int64(v), 0).UTC()
	}
	if t.Year() < 2000 || t.Year() > 2100 {
		return time.Time{}, false
	}
	return t, true
}
