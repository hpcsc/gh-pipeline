package server

import "strings"

const fullSHALength = 40

type commitInput string

func commitInputOf(raw string) commitInput {
	return commitInput(strings.TrimSpace(raw))
}

func (i commitInput) fullSHA() (string, bool) {
	if len(i) != fullSHALength || !i.isHexadecimal() {
		return "", false
	}
	return strings.ToLower(string(i)), true
}

func (i commitInput) isHexadecimal() bool {
	return strings.Trim(strings.ToLower(string(i)), "0123456789abcdef") == ""
}
