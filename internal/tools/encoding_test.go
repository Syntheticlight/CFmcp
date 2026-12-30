package tools

import (
	"runtime"
	"testing"
)

func TestDecodeCommandOutput(t *testing.T) {
	utf8Text := "hello 世界"
	if got := decodeCommandOutput([]byte(utf8Text)); got != utf8Text {
		t.Fatalf("UTF-8 output modified: %q", got)
	}

	if runtime.GOOS == "windows" {
		// "中文" encoded in GBK/GB18030
		gbk := []byte{0xD6, 0xD0, 0xCE, 0xC4}
		if got := decodeCommandOutput(gbk); got != "中文" {
			t.Fatalf("expected GB18030 decode to '中文', got %q", got)
		}
	}
}
