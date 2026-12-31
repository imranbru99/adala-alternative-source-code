package intake

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestTables(t *testing.T) {
	b, err := CSV([]byte("id;text;shop\n1;\"Hello; you\";North\n2;two;three;four\n3;Bad \"quote;x\n4;Fine;South\n5;;x\n6;\"never closed;x\n7;lost;x\n"), "")
	if err != nil || len(b.Records) != 2 || b.Records[0].Text != "Hello; you" || b.Records[0].More["shop"] != "North" || b.Records[1].Ref != "4" {
		t.Fatalf("%+v %v", b, err)
	}
	lines := []int{}
	for _, p := range b.Problems {
		lines = append(lines, p.Line)
	}
	if len(lines) != 4 || lines[0] != 3 || lines[1] != 4 || lines[2] != 6 || lines[3] != 7 {
		t.Errorf("problems %+v", b.Problems)
	}
	if _, err := CSV([]byte("a,b\n1,2"), ""); err == nil {
		t.Error("no text column")
	}
	if _, err := CSV([]byte("text,text\n1,2"), ""); err == nil {
		t.Error("two text columns")
	}
	if b, err := CSV([]byte("id,Message\n1,hi"), "message"); err != nil || b.Records[0].Text != "hi" {
		t.Error(err)
	}
	u := []byte{0xFF, 0xFE}
	for _, x := range utf16.Encode([]rune("text\nGrüße 😀\n")) {
		u = binary.LittleEndian.AppendUint16(u, x)
	}
	if b, err := CSV(u, ""); err != nil || b.Records[0].Text != "Grüße 😀" || b.Note == "" {
		t.Error("UTF-16", b, err)
	}
	if b, err := CSV([]byte("text\nCaf\xe9 \x80 5\n"), ""); err != nil || b.Records[0].Text != "Café € 5" || b.Note == "" {
		t.Error("Windows-1252", b, err)
	}
	if _, err := CSV([]byte("PK\x03\x04\x00\x00text"), ""); err == nil {
		t.Error("a zip file is not a table")
	}
	if _, err := CSV([]byte("text\n"+strings.Repeat("a\n", MaxRows+1)), ""); err == nil {
		t.Error("too many lines")
	}
	j, err := Lines([]byte("{\"text\":\"a\",\"id\":7,\"n\":[1]}\nnot json\n[]\n{\"text\":null}\n\n{\"text\":\"b\\u0000c\"}"), "")
	if err != nil || len(j.Records) != 2 || j.Records[0].Ref != "7" || j.Records[1].Text != "bc" || len(j.Problems) != 3 {
		t.Errorf("%+v %v", j, err)
	}
}

func TestHide(t *testing.T) {
	for in, want := range map[string]string{
		"Write to Ann.B@mail.example or ann.b@MAIL.example": "Write to [mail 1] or [mail 1]",
		"Call +880 1712-345678 now":                         "Call [number 1] now",
		"IBAN DE89 3704 0044 0532 0130 00.":                 "IBAN [iban 1].",
		"see https://a.example/x?token=1 ok":                "see [link 1] ok",
		"on 2026-12-31 at 9:30, order 12345":                "on 2026-12-31 at 9:30, order 12345",
		"card 4111 1111 1111 1111":                          "card [number 1]",
	} {
		if got, _ := Hide(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestDuplicates(t *testing.T) {
	a, b := Finger("The ferry was late, again!"), Finger("the FERRY was late again")
	if a.Equal != b.Equal {
		t.Error("only marks differ")
	}
	if Finger("😀").Equal == Finger("😡").Equal {
		t.Error("texts of signs only")
	}
	long := strings.Repeat("The harbour office answered my letter about the lost suitcase after nine days. ", 6)
	if x, y := Finger(long+"Good evening"), Finger(long+"Good morning"); !Alike(x.Near, y.Near) {
		t.Error("nearly the same texts")
	}
	if x, y := Finger(long), Finger("A completely different message about the price of coffee in the small shop on the pier"); Alike(x.Near, y.Near) {
		t.Error("different texts")
	}
	for d := range 4 { // three different bits always leave one of the four parts untouched
		p, q := uint64(0x1234567890ABCDEF), uint64(0x1234567890ABCDEF)
		for i := range d {
			q ^= 1 << (i*17 + 3)
		}
		x, y, hit := Bands(p), Bands(q), false
		for i := range x {
			hit = hit || x[i] == y[i]
		}
		if !hit {
			t.Error("parts", d)
		}
	}
}

func photo(w, h int) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetRGBA(x, y, color.RGBA{uint8(255 * x / w), uint8(255 * y / h), 90, 255})
		}
	}
	for y := range h / 4 { // a white corner at the upper left
		for x := range w / 4 {
			m.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	return m
}

// turned stores a picture lying the way a camera would, together with the note how to turn it.
func turned(t *testing.T, up *image.RGBA, turn int, o binary.AppendByteOrder, mark string) []byte {
	w, h := up.Rect.Dx(), up.Rect.Dy()
	sw, sh := w, h
	if turn > 4 {
		sw, sh = h, w
	}
	s := image.NewRGBA(image.Rect(0, 0, sw, sh))
	for y := range sh {
		for x := range sw {
			ux, uy := x, y
			switch turn {
			case 2:
				ux = w - 1 - x
			case 3:
				ux, uy = w-1-x, h-1-y
			case 4:
				uy = h - 1 - y
			case 5:
				ux, uy = y, x
			case 6:
				ux, uy = w-1-y, x
			case 7:
				ux, uy = w-1-y, h-1-x
			case 8:
				ux, uy = y, h-1-x
			}
			s.SetRGBA(x, y, up.RGBAAt(ux, uy))
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, s, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	e := []byte("Exif\x00\x00" + mark)
	e = o.AppendUint16(e, 42)
	e = o.AppendUint32(e, 8)
	e = o.AppendUint16(e, 1)
	e = o.AppendUint16(e, 0x0112)
	e = o.AppendUint16(e, 3)
	e = o.AppendUint32(e, 1)
	e = o.AppendUint16(e, uint16(turn))
	e = append(e, "\x00\x00\x00\x00\x00\x00GPS 23.8103 N 90.4125 E"...)
	out := append([]byte{0xFF, 0xD8, 0xFF, 0xE1}, byte((len(e)+2)>>8), byte(len(e)+2))
	return append(append(out, e...), b.Bytes()[2:]...)
}

func TestTurnedPictures(t *testing.T) {
	up := photo(160, 80)
	for turn := 1; turn <= 8; turn++ {
		o, mark := binary.AppendByteOrder(binary.LittleEndian), "II"
		if turn%2 == 0 {
			o, mark = binary.BigEndian, "MM"
		}
		p, err := ReadPicture(turned(t, up, turn, o, mark))
		if err != nil || p.W != 160 || p.H != 80 {
			t.Fatalf("turn %d: %dx%d %v", turn, p.W, p.H, err)
		}
		if bytes.Contains(p.Data, []byte("GPS")) || bytes.Contains(p.Data, []byte("Exif")) {
			t.Errorf("turn %d: the hidden data is still there", turn)
		}
		m, err := jpeg.Decode(bytes.NewReader(p.Data))
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range [][2]int{{10, 8}, {150, 8}, {10, 70}, {150, 70}} {
			r1, g1, _, _ := up.At(q[0], q[1]).RGBA()
			r2, g2, _, _ := m.At(q[0], q[1]).RGBA()
			if d := int(r1>>8) - int(r2>>8); d > 25 || d < -25 {
				t.Errorf("turn %d at %v: red %d, %d", turn, q, r1>>8, r2>>8)
			}
			if d := int(g1>>8) - int(g2>>8); d > 25 || d < -25 {
				t.Errorf("turn %d at %v: green %d, %d", turn, q, g1>>8, g2>>8)
			}
		}
	}
}

func TestBadPictures(t *testing.T) {
	var b bytes.Buffer
	_ = png.Encode(&b, photo(40, 30))
	good := b.Bytes()
	if p, err := ReadPicture(good); err != nil || p.W != 40 {
		t.Fatal(err)
	}
	bomb := bytes.Clone(good) // a small file that says it is 60,000 pixels wide and high
	binary.BigEndian.PutUint32(bomb[16:], 60000)
	binary.BigEndian.PutUint32(bomb[20:], 60000)
	binary.BigEndian.PutUint32(bomb[29:], crc32.ChecksumIEEE(bomb[12:29]))
	for name, x := range map[string][]byte{"bomb": bomb, "cut": good[:len(good)/2], "text": []byte("<svg onload=alert(1)>"), "empty": nil, "gif": []byte("GIF89a\x10\x00\x10\x00\x00\x00\x00;")} {
		if _, err := ReadPicture(x); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
	for i := range 400 { // damaged notes about the turn must not crash anything
		x := turned(t, photo(16, 16), 6, binary.BigEndian, "MM")
		x[4+i%60] ^= byte(1 + i)
		_, _ = ReadPicture(x)
	}
	big := photo(3000, 1000)
	b.Reset()
	_ = png.Encode(&b, big)
	p, err := ReadPicture(b.Bytes())
	if err != nil || p.W != 3000 || p.H != 1000 {
		t.Fatal(err)
	}
	if c, _, _ := image.DecodeConfig(bytes.NewReader(p.Data)); c.Width != 1600 || c.Height != 533 {
		t.Error("the stored copy is", c.Width, c.Height)
	}
}
