// 文件说明：stdlib_integration_test.go — 验证脚本能导入并执行新增标准库。
//
// 用法：在 gofunction 目录运行 go test ./packages。
// 调用架构：测试 → gofunction 公共 API → 解释器与标准库绑定。
// 主要符号：TestStdlibScript、TestUnregisteredHostFunctions。

package packages_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linkxzhou/SimpleBase/gofunction"
	_ "github.com/linkxzhou/SimpleBase/gofunction/packages"
)

func TestStdlibScript(t *testing.T) {
	cases := []struct {
		name, source, want string
	}{
		{"json", `package main
import ("encoding/json"; "strings"; "bytes"; "fmt")
func Main(input string) string {
	var n json.Number
	if err := json.NewDecoder(strings.NewReader(input)).Decode(&n); err != nil { return err.Error() }
	var b bytes.Buffer
	fmt.Fprintf(&b, "value=%s", n.String())
	var s strings.Builder
	s.WriteString(b.String())
	return s.String()
}`, `"value=42"`},
		{"csv", `package main
import ("encoding/csv"; "strings")
func Main(_ string) string {
	r := csv.NewReader(strings.NewReader("name,value\nx,42\n"))
	rows, err := r.ReadAll()
	if err != nil { return err.Error() }
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.WriteAll(rows[1:]); err != nil { return err.Error() }
	return b.String()
}`, `"x,42\n"`},
		{"xml", `package main
import ("encoding/xml"; "strings")
func Main(_ string) string {
	var data struct { Value string ` + "`xml:\"value\"`" + ` }
	if err := xml.NewDecoder(strings.NewReader("<r><value>42</value></r>")).Decode(&data); err != nil { return err.Error() }
	return data.Value
}`, `"42"`},
		{"text", `package main
import ("bufio"; "strings"; "net/url"; "path"; "path/filepath"; "unicode"; "unicode/utf8"; "html")
func Main(_ string) string {
	s := bufio.NewScanner(strings.NewReader("https://example.com/a/../b?q=%E4%B8%AD%3C"))
	s.Split(bufio.ScanLines)
	if !s.Scan() { return "scan failed" }
	u, err := url.Parse(s.Text())
	if err != nil { return err.Error() }
	q := u.Query().Get("q")
	r, _ := utf8.DecodeRuneInString(q)
	if !unicode.IsLetter(r) || utf8.RuneCountInString(q) != 2 { return "invalid text" }
	return filepath.ToSlash(filepath.Join("root", path.Base(path.Clean(u.Path)))) + ":" + html.EscapeString(q)
}`, `"root/b:中\u0026lt;"`},
		{"hash", `package main
import ("hash"; "hash/crc32"; "crypto/hmac"; "crypto/sha256"; "crypto/sha1"; "crypto/sha512"; "crypto/md5"; "encoding/hex")
func Main(input string) string {
	data := []byte(input)
	var h hash.Hash = hmac.New(sha256.New, []byte("key"))
	h.Write(data)
	if len(h.Sum(nil)) != sha256.Size || crc32.ChecksumIEEE(data) != 891568578 { return "hash failed" }
	if len(sha1.Sum(data)) != sha1.Size || len(sha512.Sum512(data)) != sha512.Size { return "hash size" }
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}`, `"900150983cd24fb0d6963f7d28e17f72"`},
		{"compression", `package main
import ("bytes"; "compress/gzip"; "compress/zlib"; "io")
func Main(input string) string {
	var a, b bytes.Buffer
	g := gzip.NewWriter(&a)
	if _, err := g.Write([]byte(input)); err != nil { return err.Error() }
	if err := g.Close(); err != nil { return err.Error() }
	z := zlib.NewWriter(&b)
	r, err := gzip.NewReader(&a)
	if err != nil { return err.Error() }
	defer r.Close()
	if _, err := io.Copy(z, r); err != nil { return err.Error() }
	if err := z.Close(); err != nil { return err.Error() }
	rz, err := zlib.NewReader(&b)
	if err != nil { return err.Error() }
	defer rz.Close()
	data, err := io.ReadAll(io.LimitReader(rz, 2))
	if err != nil { return err.Error() }
	return string(data)
}`, `"ab"`},
		{"utilities", `package main
import ("context"; "math/big"; "math/rand"; "sort"; "strconv"; "time")
func Main(_ string) string {
	d, err := time.ParseDuration("1s")
	if err != nil { return err.Error() }
	ctx, cancel := context.WithTimeout(context.Background(), d)
	cancel()
	if ctx.Err() == nil { return "not canceled" }
	a := []int{1, 3, 2}
	sort.Slice(a, func(i, j int) bool { return a[i] > a[j] })
	if a[0] != 3 || a[2] != 1 { return "not sorted" }
	r := rand.New(rand.NewSource(1))
	if r.Intn(1) != 0 { return "random range" }
	return big.NewInt(14).Mul(big.NewInt(int64(a[0])), big.NewInt(14)).String() + strconv.FormatUint(15, 16)
}`, `"42f"`},
		{"autoimport", `package main
func Main(input string) string { return hex.EncodeToString([]byte(input)) }`, `"616263"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(`"abc"`)
			if tc.name == "json" {
				body = []byte(`"42"`)
			}
			out, err := gofunction.RunJSON(context.Background(), "stdlib", tc.name, tc.source, "Main", body)
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != tc.want {
				t.Fatalf("RunJSON = %s, want %s", out, tc.want)
			}
		})
	}
}

func TestUnregisteredHostFunctions(t *testing.T) {
	for _, tc := range []struct{ path, symbol string }{
		{"os", "os.Open"},
		{"os", "os.Getenv"},
		{"os/exec", "exec.Command"},
		{"net", "net.Dial"},
		{"path/filepath", "filepath.Glob"},
		{"path/filepath", "filepath.Abs"},
		{"net/http", "http.ListenAndServe"},
		{"archive/zip", "zip.OpenReader"},
		{"archive/zip", "zip.RegisterDecompressor"},
		{"encoding/gob", "gob.Register"},
		{"mime", "mime.AddExtensionType"},
		{"mime/multipart", "multipart.NewReader"},
	} {
		t.Run(tc.symbol, func(t *testing.T) {
			src := "package main\nimport \"" + tc.path + "\"\nvar _ = " + tc.symbol
			_, err := gofunction.BuildProgram("stdlib", "restricted", src)
			if err == nil || !strings.Contains(err.Error(), "undefined: "+tc.symbol) {
				t.Fatalf("expected %s to be undefined, got %v", tc.symbol, err)
			}
		})
	}
}
