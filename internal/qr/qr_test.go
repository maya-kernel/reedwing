package qr

import (
	"errors"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// testdata/setup.txt was drawn by another QR code program.
func TestTheCodeIsTheSameAsElsewhere(t *testing.T) {
	want, err := os.ReadFile("testdata/setup.txt")
	if err != nil {
		t.Fatal(err)
	}
	path, err := Path("otpauth://totp/Reedwing?issuer=Reedwing&secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ")
	if err != nil {
		t.Fatal(err)
	}
	if got := draw(t, path); got != strings.ReplaceAll(string(want), "\r", "") {
		t.Errorf("the code is\n%s", got)
	}
}

func TestATextThatIsTooLong(t *testing.T) {
	if _, err := Path(strings.Repeat("a", maxTextBytes)); err != nil {
		t.Errorf("the longest text gave %v", err)
	}
	if _, err := Path(strings.Repeat("a", maxTextBytes+1)); !errors.Is(err, ErrTooLong) {
		t.Errorf("a longer text gave %v", err)
	}
}

var run = regexp.MustCompile(`M(\d+) (\d+)h(\d+)`)

func draw(t *testing.T, path string) string {
	t.Helper()
	rows := make([][]byte, Size)
	for row := range rows {
		rows[row] = []byte(strings.Repeat(".", Size) + "\n")
	}
	for _, found := range run.FindAllStringSubmatch(path, -1) {
		column, columnErr := strconv.Atoi(found[1])
		row, rowErr := strconv.Atoi(found[2])
		length, lengthErr := strconv.Atoi(found[3])
		if err := errors.Join(columnErr, rowErr, lengthErr); err != nil {
			t.Fatal(err)
		}
		copy(rows[row][column:], strings.Repeat("#", length))
	}
	var drawn strings.Builder
	for _, row := range rows {
		drawn.Write(row)
	}
	return drawn.String()
}
