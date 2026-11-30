// 文件说明：format_integration_test.go — 验证标准库格式处理能在脚本中执行。
//
// 用法：在 gofunction 目录运行 go test ./packages -run TestDataFormats。
// 调用架构：测试 → gofunction.RunJSON → 解释器与绑定表。
// 主要符号：TestDataFormats。

package packages_test

import (
	"context"
	"testing"

	"github.com/linkxzhou/SimpleBase/gofunction"
)

func TestDataFormats(t *testing.T) {
	for _, tc := range []struct{ name, script, want string }{
		{"json-tokens", `package main
import ("encoding/json"; "strings")
func Main(_ string) string {
	d := json.NewDecoder(strings.NewReader("[42]"))
	d.UseNumber()
	var tok json.Token
	tok, err := d.Token()
	if err != nil || tok.(json.Delim) != json.Delim('[') { return "delimiter" }
	tok, err = d.Token()
	if err != nil { return err.Error() }
	return tok.(json.Number).String()
}`, `"42"`},
		{"json-diagnostic", `package main
import ("encoding/json"; "errors"; "strconv")
func Main(_ string) string {
	var dst any
	var syntax *json.SyntaxError
	if !errors.As(json.Unmarshal([]byte("[!]"), &dst), &syntax) { return "missing syntax error" }
	return strconv.FormatInt(syntax.Offset, 10)
}`, `"2"`},
		{"xml-tokens", `package main
import ("encoding/xml"; "strings")
func Main(_ string) string {
	var src xml.TokenReader = xml.NewDecoder(strings.NewReader("<item><!--note--></item>"))
	d := xml.NewTokenDecoder(src)
	tok, err := d.Token()
	if err != nil { return err.Error() }
	start := tok.(xml.StartElement).Name.Local
	tok, err = d.Token()
	if err != nil { return err.Error() }
	return start + ":" + string(xml.CopyToken(tok).(xml.Comment))
}`, `"item:note"`},
		{"csv-diagnostic", `package main
import ("encoding/csv"; "errors"; "strconv"; "strings")
func Main(_ string) string {
	r := csv.NewReader(strings.NewReader("a;b\nc\n"))
	r.Comma = ';'
	record, err := r.Read()
	if err != nil { return err.Error() }
	_, err = r.Read()
	var parse *csv.ParseError
	if !errors.Is(err, csv.ErrFieldCount) || !errors.As(err, &parse) { return "missing parse error" }
	return record[1] + ":" + strconv.Itoa(parse.Line)
}`, `"b:2"`},
		{"text-encodings", `package main
import ("bytes"; "encoding/ascii85"; "encoding/base32"; "encoding/base64"; "io"; "strings")
func Main(input string) string {
	s := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString([]byte(input))
	buf := new(bytes.Buffer)
	w := ascii85.NewEncoder(buf)
	if _, err := io.WriteString(w, s); err != nil { return err.Error() }
	if err := w.Close(); err != nil { return err.Error() }
	r := ascii85.NewDecoder(buf)
	b, err := io.ReadAll(r)
	if err != nil { return err.Error() }
	b, err = io.ReadAll(base32.NewDecoder(base32.StdEncoding.WithPadding(base32.NoPadding), bytes.NewReader(b)))
	if err != nil { return err.Error() }
	encoded := base64.StdEncoding.EncodeToString(b)
	b, err = io.ReadAll(base64.NewDecoder(base64.StdEncoding, strings.NewReader(encoded)))
	if err != nil { return err.Error() }
	return string(b)
}`, `"abc"`},
		{"binary-formats", `package main
import ("bytes"; "encoding/asn1"; "encoding/binary"; "encoding/gob"; "encoding/pem"; "strconv")
func Main(_ string) string {
	var order binary.ByteOrder = binary.BigEndian
	buf, err := binary.Append(nil, order, uint32(42))
	if err != nil { return err.Error() }
	var n uint32
	if _, err := binary.Decode(buf, order, &n); err != nil { return err.Error() }
	buf = binary.AppendUvarint(nil, uint64(n))
	v, err := binary.ReadUvarint(bytes.NewReader(buf))
	if err != nil { return err.Error() }
	der, err := asn1.Marshal(int(v))
	if err != nil { return err.Error() }
	block, _ := pem.Decode(pem.EncodeToMemory(&pem.Block{Type: "DATA", Bytes: der}))
	var x int
	if _, err := asn1.Unmarshal(block.Bytes, &x); err != nil { return err.Error() }
	var memory bytes.Buffer
	if err := gob.NewEncoder(&memory).Encode(x); err != nil { return err.Error() }
	if err := gob.NewDecoder(&memory).Decode(&x); err != nil { return err.Error() }
	return strconv.Itoa(x)
}`, `"42"`},
		{"mime", `package main
import ("encoding"; "io"; "mime"; "mime/quotedprintable"; "strings"; "time")
func Main(_ string) string {
	var stamp encoding.TextMarshaler = time.Unix(0, 0).UTC()
	if _, err := stamp.MarshalText(); err != nil { return err.Error() }
	header := mime.QEncoding.Encode("utf-8", "café")
	var d mime.WordDecoder
	word, err := d.DecodeHeader(header)
	if err != nil { return err.Error() }
	kind, _, err := mime.ParseMediaType("text/plain; charset=utf-8")
	if err != nil { return err.Error() }
	b, err := io.ReadAll(quotedprintable.NewReader(strings.NewReader("caf=C3=A9")))
	if err != nil { return err.Error() }
	return kind + ":" + word + ":" + string(b)
}`, `"text/plain:café:café"`},
		{"zip", `package main
import ("archive/zip"; "bytes"; "io")
func Main(input string) string {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.CreateHeader(&zip.FileHeader{Name: "data.txt", Method: zip.Deflate})
	if err != nil { return err.Error() }
	if _, err := io.WriteString(f, input); err != nil { return err.Error() }
	if err := w.Close(); err != nil { return err.Error() }
	var src io.ReaderAt = bytes.NewReader(b.Bytes())
	r, err := zip.NewReader(src, int64(b.Len()))
	if err != nil { return err.Error() }
	name := r.File[0].Name
	entry, err := r.Open(name)
	if err != nil { return err.Error() }
	defer entry.Close()
	data, err := io.ReadAll(entry)
	if err != nil { return err.Error() }
	return name + ":" + string(data)
}`, `"data.txt:abc"`},
		{"tar", `package main
import ("archive/tar"; "bytes"; "io")
func Main(input string) string {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	if err := w.WriteHeader(&tar.Header{Name: "data.txt", Mode: 0600, Size: int64(len(input)), Typeflag: tar.TypeReg}); err != nil { return err.Error() }
	if _, err := io.WriteString(w, input); err != nil { return err.Error() }
	if err := w.Close(); err != nil { return err.Error() }
	r := tar.NewReader(&b)
	h, err := r.Next()
	if err != nil { return err.Error() }
	data, err := io.ReadAll(r)
	if err != nil { return err.Error() }
	return h.Name + ":" + string(data)
}`, `"data.txt:abc"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := gofunction.RunJSON(context.Background(), "formats", tc.name, tc.script, "Main", []byte(`"abc"`))
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != tc.want {
				t.Fatalf("RunJSON = %s, want %s", out, tc.want)
			}
		})
	}
}
