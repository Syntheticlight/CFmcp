//go:build windows

package tools

import (
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// decodeCommandOutput preserves valid UTF-8 and transparently converts legacy
// Windows GBK/GB18030 console output so Chinese text is never garbled.
func decodeCommandOutput(raw []byte) string {
	if len(raw) == 0 || utf8.Valid(raw) {
		return string(raw)
	}
	decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw)
	if err != nil {
		return string(raw)
	}
	return string(decoded)
}
