package text

import (
	"fmt"
	"io"
	"time"
)

func WriteRefreshError(w io.Writer, err error, at time.Time, again time.Duration) error {
	_, writeErr := fmt.Fprintf(w, "%s  the refresh cannot reach GitHub: %s; the next refresh tries again in %s\n", at.Format("15:04:05"), withoutControlCharacters(err.Error()), Duration(again))
	return writeErr
}
