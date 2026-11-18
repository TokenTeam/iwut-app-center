package domain

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"strconv"
)

type RuntimeScriptBinding struct {
	ScopeName, ResourceID, VersionID, Format, Digest string
	ByteLength, SourceRevision                       int64
	TargetDigest                                     string
	Unavailable                                      bool
}

// ScriptBindingsDigest includes the exact target and the current source
// confirmation. The caller supplies bindings in ascending scope-name order.
func ScriptBindingsDigest(bindings []RuntimeScriptBinding) string {
	h := sha256.New()
	write := func(value string) {
		var length [8]byte
		binary.BigEndian.PutUint64(length[:], uint64(len(value)))
		_, _ = h.Write(length[:])
		_, _ = h.Write([]byte(value))
	}
	write("iwut-script-runtime-bindings-v1")
	for _, binding := range bindings {
		for _, field := range []string{binding.ScopeName, binding.ResourceID, binding.VersionID, binding.Format, binding.Digest,
			strconv.FormatInt(binding.ByteLength, 10), strconv.FormatInt(binding.SourceRevision, 10), binding.TargetDigest} {
			write(field)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
