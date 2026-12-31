package core

import (
	"sort"
	"strings"
	"unicode"
)

// EntityAliasKVKey returns the KVStore key storing canonical entity aliases for ns.
func EntityAliasKVKey(ns string) string {
	return "entity:aliases:" + ns
}

// EntityAliasStore persists canonical entity names mapped to their known aliases.
type EntityAliasStore struct {
	CanonicalToAliases map[string][]string `json:"canonical_to_aliases"`
}

// Register adds aliases for canonical (case-insensitively deduplicated).
func (s *EntityAliasStore) Register(canonical string, aliases ...string) {
	canonical = strings.TrimSpace(canonical)
	if canonical == "" {
		return
	}
	if s.CanonicalToAliases == nil {
		s.CanonicalToAliases = make(map[string][]string)
	}
	existing := s.CanonicalToAliases[canonical]
	seen := make(map[string]bool, len(existing)+len(aliases))
	for _, a := range existing {
		seen[strings.ToLower(strings.TrimSpace(a))] = true
	}
	for _, a := range aliases {
		clean := strings.TrimSpace(a)
		if clean == "" || strings.EqualFold(clean, canonical) {
			continue
		}
		key := strings.ToLower(clean)
		if !seen[key] {
			seen[key] = true
			existing = append(existing, clean)
		}
	}
	sort.Strings(existing)
	s.CanonicalToAliases[canonical] = existing
}

// AliasLookup builds a lowercase alias -> canonical lookup map.
func (s *EntityAliasStore) AliasLookup() map[string]string {
	out := make(map[string]string)
	if s == nil {
		return out
	}
	for canonical, aliases := range s.CanonicalToAliases {
		out[strings.ToLower(canonical)] = canonical
		for _, a := range aliases {
			out[strings.ToLower(strings.TrimSpace(a))] = canonical
		}
	}
	return out
}

// MatchCanonicalEntities inspects text and returns sorted canonical entity names
// whose canonical form or any registered alias appears at token boundaries.
func (s *EntityAliasStore) MatchCanonicalEntities(text string) []string {
	if s == nil || len(s.CanonicalToAliases) == 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	lookup := s.AliasLookup()
	lowerText := strings.ToLower(text)
	matched := make(map[string]bool)
	for term, canonical := range lookup {
		if containsWholeTerm(lowerText, term) {
			matched[canonical] = true
		}
	}
	if len(matched) == 0 {
		return nil
	}
	out := make([]string, 0, len(matched))
	for c := range matched {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

// ExpandEntity returns all equivalent names (canonical + aliases) for entity.
func (s *EntityAliasStore) ExpandEntity(entity string) []string {
	entity = strings.TrimSpace(entity)
	if entity == "" {
		return nil
	}
	if s == nil || len(s.CanonicalToAliases) == 0 {
		return []string{entity}
	}
	lookup := s.AliasLookup()
	canonical, ok := lookup[strings.ToLower(entity)]
	if !ok {
		return []string{entity}
	}
	out := make([]string, 0, 1+len(s.CanonicalToAliases[canonical]))
	out = append(out, canonical)
	out = append(out, s.CanonicalToAliases[canonical]...)
	return out
}

// ContainsWholeTerm reports whether needle appears inside haystack on non-alphanumeric boundaries.
func ContainsWholeTerm(haystack, needle string) bool {
	return containsWholeTerm(strings.ToLower(haystack), strings.ToLower(strings.TrimSpace(needle)))
}

func containsWholeTerm(lowerHaystack, lowerNeedle string) bool {
	if lowerNeedle == "" || lowerHaystack == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(lowerHaystack[offset:], lowerNeedle)
		if idx < 0 {
			return false
		}
		start := offset + idx
		end := start + len(lowerNeedle)
		leftOK := start == 0 || !isWordRune(rune(lowerHaystack[start-1]))
		rightOK := end == len(lowerHaystack) || !isWordRune(rune(lowerHaystack[end]))
		if leftOK && rightOK {
			return true
		}
		offset = start + 1
	}
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}
