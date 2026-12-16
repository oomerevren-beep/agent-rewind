package cli

import "regexp"

// credentialMarkerRe matches high-confidence credential shapes (cloud keys,
// token prefixes, PEM private-key headers). It is a heuristic tripwire for
// export/doctor warnings — NOT a DLP scanner: custom secrets in arbitrary
// formats will not match. Matched material is never printed; warnings name
// only the containing path.
var credentialMarkerRe = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----|AKIA[0-9A-Z]{16}|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|sk-proj-[A-Za-z0-9_-]{10,}|sk-[A-Za-z0-9]{32,}|xox[bpars]-[A-Za-z0-9-]{10,}|AIza[0-9A-Za-z_-]{10,}|glpat-[A-Za-z0-9_-]{10,}`)

func looksLikeCredential(data []byte) bool {
	return credentialMarkerRe.Match(data)
}
