package app

import (
	"bytes"
	"compress/gzip"
	"io"
	"testing"
)

func TestOpenScriptDetectsGzip(t *testing.T) {
	const script = "SELECT 1;\nSELECT 2;\n"
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(script))
	_ = zw.Close()

	for name, input := range map[string][]byte{"plain": []byte(script), "gzip": gz.Bytes()} {
		r, closeFn, err := openScript(bytes.NewReader(input))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := io.ReadAll(r)
		closeFn()
		if err != nil || string(got) != script {
			t.Fatalf("%s: got %q, %v", name, got, err)
		}
	}
}

func TestCountingReaderCountsRawBytes(t *testing.T) {
	c := &countingReader{r: bytes.NewReader(make([]byte, 1234))}
	if _, err := io.Copy(io.Discard, c); err != nil {
		t.Fatal(err)
	}
	if c.n.Load() != 1234 {
		t.Fatalf("counted %d", c.n.Load())
	}
}
