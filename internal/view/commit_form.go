package view

import (
	"errors"
	"fmt"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

type commitForm struct {
	Branch        string
	Input         string
	Message       string
	StartsAgainAt *shownTime
}

func newCommitForm(branch, input string, failure error) commitForm {
	form := commitForm{Branch: branch}
	if failure == nil {
		return form
	}
	form.Input = input
	if refusal, refused := errors.AsType[*github.RateLimitRefusal](failure); refused {
		startsAgainAt := newShownTime(refusal.Until)
		form.StartsAgainAt = &startsAgainAt
		form.Message = fmt.Sprintf("The board cannot open %q now: a rate limit stops its reads from GitHub.", input)
		return form
	}
	form.Message = fmt.Sprintf("The board cannot open %q: %v.", input, failure)
	return form
}
