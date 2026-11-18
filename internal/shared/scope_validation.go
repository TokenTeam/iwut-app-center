package shared

import (
	"slices"
	"strings"
)

type ScopeValidationItem struct {
	Name             string
	Revision         int64
	Requestable      bool
	Available        bool
	LocalScriptProof bool
	SourceRevision   int64
	SourceDigest     string
}

func ValidScopeValidation(items []ScopeValidationItem, allowLocalScriptProof bool) bool {
	if items == nil || len(items) > 32 {
		return false
	}
	for i, item := range items {
		if item.Name == "" || (i > 0 && items[i-1].Name >= item.Name) {
			return false
		}
		isScript := strings.HasPrefix(item.Name, "script.")
		if item.LocalScriptProof {
			if !allowLocalScriptProof || !isScript || item.Revision != 0 || item.Requestable || item.Available || item.SourceRevision != 0 || item.SourceDigest != "" {
				return false
			}
		} else if item.Revision < 1 || !item.Requestable ||
			isScript && (item.SourceRevision < 1 || !ValidScriptDigest(item.SourceDigest)) ||
			!isScript && (item.SourceRevision != 0 || item.SourceDigest != "") {
			return false
		}
	}
	return true
}

func ScopeValidationMatches[T ~string](items []ScopeValidationItem, names []T, allowLocalScriptProof bool) bool {
	if !ValidScopeValidation(items, allowLocalScriptProof) || len(items) != len(names) {
		return false
	}
	names = slices.Clone(names)
	slices.Sort(names)
	for i, name := range names {
		if string(name) != items[i].Name {
			return false
		}
	}
	return true
}
