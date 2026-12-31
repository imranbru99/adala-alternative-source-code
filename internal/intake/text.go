// Package intake reads what comes in: tables, lines of JSON, pictures. It hides personal data and finds duplicates.
package intake

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math/bits"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/imranbru99/adala-alternative-source-code/internal/scheme"
)

// Limits of one file.
const (
	MaxRows = 20000
	MaxText = 20000 // characters in one text
)

// Record is one incoming item. More holds the other columns of its row.
type Record struct {
	Line      int
	Ref, Text string
	Answer    string // only from the column checked_answer
	More      map[string]string
}

// Problem is a line that could not be taken.
type Problem struct {
	Line int
	Why  string
}

// Batch is the content of a file.
type Batch struct {
	Records  []Record
	Problems []Problem
	Note     string // how the letters were read, when that was a guess
}

// Decode turns bytes into text and says so when it had to guess the encoding.
func Decode(b []byte) (string, string, error) {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		b = b[3:]
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}), bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		var o binary.ByteOrder = binary.LittleEndian
		if b[0] == 0xFE {
			o = binary.BigEndian
		}
		b = b[2:]
		if len(b)%2 != 0 {
			return "", "", errors.New("the file says it is UTF-16, but its length is odd")
		}
		u := make([]uint16, len(b)/2)
		for i := range u {
			u[i] = o.Uint16(b[2*i:])
		}
		return string(utf16.Decode(u)), "The file was read as UTF-16.", nil
	}
	if utf8.Valid(b) {
		if bytes.IndexByte(b, 0) >= 0 {
			return "", "", errors.New("the file holds zero bytes, so it is not a text file")
		}
		return string(b), "", nil
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return "", "", errors.New("the file is not a text file")
	}
	var s strings.Builder
	for _, c := range b {
		if c < 0x80 || c >= 0xA0 {
			s.WriteRune(rune(c))
		} else {
			s.WriteRune([]rune("€\ufffd‚ƒ„…†‡ˆ‰Š‹Œ\ufffdŽ\ufffd\ufffd‘’“”•–—˜™š›œ\ufffdžŸ")[c-0x80])
		}
	}
	return s.String(), "The file is not UTF-8. It was read as Windows-1252; check letters with accents.", nil
}

func clean(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(strings.ToValidUTF8(s, "\ufffd"), "\r\n", "\n"), "\r", "\n")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s))
}

// Text checks one text and brings its line ends and spaces into one form.
func Text(s string) (string, error) {
	if s = clean(s); s == "" {
		return "", errors.New("the text is empty")
	}
	if utf8.RuneCountInString(s) > MaxText {
		return "", fmt.Errorf("the text is longer than %d characters", MaxText)
	}
	return s, nil
}

func (b *Batch) add(line int, row map[string]string) {
	r := Record{Line: line, More: map[string]string{}}
	var err error
	if r.Text, err = Text(row["text"]); err != nil {
		b.Problems = append(b.Problems, Problem{line, err.Error()})
		return
	}
	if r.Ref = clean(row["id"]); utf8.RuneCountInString(r.Ref) > 120 {
		b.Problems = append(b.Problems, Problem{line, "the id is longer than 120 characters"})
		return
	}
	r.Answer = strings.TrimSpace(row["checked_answer"])
	for k, v := range row {
		if v = clean(v); v != "" && k != "text" && k != "id" && k != "checked_answer" && k != "" {
			if rs := []rune(v); len(rs) > 500 {
				v = string(rs[:500])
			}
			r.More[k] = v
		}
	}
	b.Records = append(b.Records, r)
}

// CSV reads a table with a header. The column for the text is called text, unless col says otherwise.
func CSV(raw []byte, col string) (Batch, error) {
	s, note, err := Decode(raw)
	out := Batch{Note: note}
	if err != nil {
		return out, err
	}
	first, _, _ := strings.Cut(s, "\n")
	sep := ','
	for _, c := range []rune{';', '\t'} {
		if strings.Count(first, string(c)) > strings.Count(first, string(sep)) {
			sep = c
		}
	}
	r := csv.NewReader(strings.NewReader(s))
	r.Comma, r.FieldsPerRecord = sep, -1
	head, err := r.Read()
	if err != nil {
		return out, errors.New("the first line has to name the columns")
	}
	if col = strings.ToLower(strings.TrimSpace(col)); col == "" {
		col = "text"
	}
	names, has := make([]string, len(head)), false
	for i, h := range head {
		if names[i] = strings.ToLower(strings.TrimSpace(h)); names[i] == col {
			names[i], has = "text", true
		} else if names[i] == "text" {
			names[i] = "text_"
		}
		if n := []rune(names[i]); len(n) > 60 {
			names[i] = string(n[:60])
		}
		if slices.Contains(names[:i], names[i]) && names[i] != "" {
			return out, fmt.Errorf("the column %q is there twice", names[i])
		}
	}
	if !has {
		return out, fmt.Errorf("there is no column called %q in the first line", col)
	}
	for {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		var pe *csv.ParseError
		if errors.As(err, &pe) {
			why := "the quotation marks of this line do not fit"
			if pe.Err == csv.ErrQuote && pe.StartLine < pe.Line {
				why = "a quotation mark is opened here and closed wrongly or not at all; the lines up to " + fmt.Sprint(pe.Line) + " were not taken"
			}
			out.Problems = append(out.Problems, Problem{pe.StartLine, why})
			continue
		}
		if err != nil {
			return out, errors.New("the file could not be read to its end")
		}
		line, _ := r.FieldPos(0)
		if len(row) != len(names) {
			out.Problems = append(out.Problems, Problem{line, fmt.Sprintf("the line has %d columns and the first line %d", len(row), len(names))})
			continue
		}
		if len(out.Records) == MaxRows {
			return out, fmt.Errorf("the file has more than %d lines; split it", MaxRows)
		}
		m := map[string]string{}
		for i, v := range row {
			m[names[i]] = v
		}
		out.add(line, m)
	}
	return out, nil
}

// Lines reads one JSON object per line.
func Lines(raw []byte, col string) (Batch, error) {
	s, note, err := Decode(raw)
	out := Batch{Note: note}
	if err != nil {
		return out, err
	}
	if col = strings.TrimSpace(col); col == "" {
		col = "text"
	}
	for i, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if len(out.Records) == MaxRows {
			return out, fmt.Errorf("the file has more than %d lines; split it", MaxRows)
		}
		var o map[string]json.RawMessage
		if json.Unmarshal([]byte(l), &o) != nil || o == nil {
			out.Problems = append(out.Problems, Problem{i + 1, "this line is not a JSON object"})
			continue
		}
		m := map[string]string{}
		for k, v := range o {
			t := ""
			if json.Unmarshal(v, &t) != nil {
				if t = string(v); t == "null" {
					t = ""
				}
			}
			switch {
			case k == col:
				k = "text"
			case k == "text":
				k = "text_"
			case k == "id" || k == "checked_answer":
			case utf8.RuneCountInString(k) > 60:
				continue
			}
			m[k] = t
		}
		out.add(i+1, m)
	}
	return out, nil
}

var hides = []struct {
	name string
	re   *regexp.Regexp
}{
	{"mail", regexp.MustCompile(`[\pL\pN._%+'\-]+@[\pL\pN\-]+(?:\.[\pL\pN\-]+)+`)},
	{"link", regexp.MustCompile(`(?i)\bhttps?://[^\s<>"]+`)},
	{"iban", regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,3})?\b`)},
	{"number", regexp.MustCompile(`\+?\(?\d(?:[ \t./()\-]{0,3}\d){6,18}`)},
}

var (
	dates = regexp.MustCompile(`^(?:\d{4}[-./]\d{1,2}[-./]\d{1,2}|\d{1,2}[-./]\d{1,2}[-./]\d{4})$`)
)

// Hide replaces mail addresses, links, account numbers and long numbers. The same value gets the same stand-in within a text.
// Names of people are not recognised.
func Hide(s string) (string, int) {
	n := 0
	for _, h := range hides {
		seen := map[string]int{}
		s = h.re.ReplaceAllStringFunc(s, func(m string) string {
			if h.name == "number" && dates.MatchString(m) {
				return m
			}
			k := strings.ToLower(strings.Map(func(r rune) rune {
				if unicode.IsSpace(r) || strings.ContainsRune("-./()", r) && h.name != "mail" && h.name != "link" {
					return -1
				}
				return r
			}, m))
			if seen[k] == 0 {
				seen[k] = len(seen) + 1
			}
			n++
			return fmt.Sprintf("[%s %d]", h.name, seen[k])
		})
	}
	return s, n
}

// Print is the fingerprint of an item. Equal is the same for texts that differ only in spaces, capitals and marks,
// Near differs in few bits for texts that are nearly the same.
type Print struct {
	Equal string
	Near  uint64
	Weak  bool // too short for a comparison by Near
}

// Finger computes the fingerprint of a text.
func Finger(s string) Print {
	t := scheme.Tokens(s)
	base := strings.Join(t, " ")
	if base == "" {
		base = strings.Join(strings.Fields(s), " ") // a text of signs only, for example emoji
	}
	h := sha256.Sum256([]byte(base))
	var sum [64]int
	put := func(w string) {
		f := fnv.New64a()
		_, _ = f.Write([]byte(w))
		x := f.Sum64() * 0x9E3779B97F4A7C15
		x ^= x >> 29
		for i := range sum {
			if x>>i&1 == 1 {
				sum[i]++
			} else {
				sum[i]--
			}
		}
	}
	for i, w := range t {
		put(w)
		if i > 0 {
			put(t[i-1] + " " + w)
		}
	}
	p := Print{Equal: hex.EncodeToString(h[:12]), Weak: len(t) < 8}
	for i, v := range sum {
		if v > 0 {
			p.Near |= 1 << i
		}
	}
	return p
}

// Apart is the number of different bits below which two items count as nearly the same.
const Apart = 3

// Alike reports whether two fingerprints belong to nearly the same item.
func Alike(a, b uint64) bool { return bits.OnesCount64(a^b) <= Apart }

// Bands splits a fingerprint into four parts. Two prints that differ in at most three bits share at least one part.
func Bands(p uint64) [4]int64 {
	return [4]int64{int64(p & 0xFFFF), int64(p >> 16 & 0xFFFF), int64(p >> 32 & 0xFFFF), int64(p >> 48)}
}
