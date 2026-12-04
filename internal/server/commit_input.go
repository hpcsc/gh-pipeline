package server

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	fullSHALength     = 40
	shortestShortSHA  = 4
	longestInputRunes = 255
)

type commitInput string

func commitInputOf(raw string) commitInput {
	return commitInput(strings.TrimSpace(raw))
}

func (i commitInput) check() error {
	switch {
	case i == "":
		return errors.New("the form needs a SHA, a pull request number such as #482, or a tag")
	case utf8.RuneCountInString(string(i)) > longestInputRunes:
		return fmt.Errorf("the form takes at most %d characters", longestInputRunes)
	case i == "." || strings.Contains(string(i), ".."):
		return errors.New("git gives the name . and a name with two dots to no tag or branch")
	}
	return nil
}

func (i commitInput) fullSHA() (string, bool) {
	if len(i) != fullSHALength || !i.isHexadecimal() {
		return "", false
	}
	return strings.ToLower(string(i)), true
}

func (i commitInput) isShortSHA() bool {
	return len(i) >= shortestShortSHA && len(i) < fullSHALength && i.isHexadecimal()
}

func (i commitInput) isHexadecimal() bool {
	return strings.Trim(strings.ToLower(string(i)), "0123456789abcdef") == ""
}
