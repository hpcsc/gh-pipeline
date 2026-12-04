package server

import (
	"errors"
	"fmt"
	"strconv"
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
	case strings.HasPrefix(string(i), "#"):
		if _, isPullRequest := i.pullRequestNumber(); !isPullRequest {
			return errors.New("a pull request is # and its number, a whole number of 1 or more, such as #482")
		}
	case i == "." || strings.Contains(string(i), ".."):
		return errors.New("git gives the name . and a name with two dots to no tag or branch")
	}
	return nil
}

func (i commitInput) pullRequestNumber() (int, bool) {
	digits, found := strings.CutPrefix(string(i), "#")
	if !found || strings.Trim(digits, "0123456789") != "" {
		return 0, false
	}
	number, err := strconv.Atoi(digits)
	return number, err == nil && number >= 1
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
