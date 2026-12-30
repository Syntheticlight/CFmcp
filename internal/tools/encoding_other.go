//go:build !windows

package tools

func decodeCommandOutput(raw []byte) string {
	return string(raw)
}
