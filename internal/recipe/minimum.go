package recipe

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"

	"github.com/BurntSushi/toml"
)

// firstWithMinimum is the first release of punch that knows the key minimum-punch. An
// older one rejects the key itself, so a lower minimum would be of no use.
const firstWithMinimum = "0.4.0"

// NoRelease stands for the version of a program that is no release of punch, and
// therefore never too old for a Recipe.
const NoRelease = ""

// NeedsPunch is the error for a Recipe that needs a newer punch than the running one.
type NeedsPunch struct {
	Minimum string // the oldest release that can use the Recipe
	Running string
}

func (e NeedsPunch) Error() string {
	return fmt.Sprintf("its Recipe needs punch %s or later, and this is %s. Run punch upgrade punch, then try again", e.Minimum, e.Running)
}

// checkMinimumPunch reports an error if the Recipe in text has an invalid minimum, or
// one newer than the running punch. It ignores all else in the Recipe, which may have
// what only a newer punch understands. A development build is never too old.
func checkMinimumPunch(text, running string) error {
	var header struct {
		Minimum *string `toml:"minimum-punch"`
	}
	if _, err := toml.Decode(text, &header); err != nil {
		return err
	}
	if header.Minimum == nil {
		return nil
	}
	minimum, ok := parseRelease(*header.Minimum)
	if !ok {
		return fmt.Errorf("minimum-punch must look like \"1.2.3\", got %q", *header.Minimum)
	}
	if first, _ := parseRelease(firstWithMinimum); slices.Compare(minimum, first) < 0 {
		return fmt.Errorf("minimum-punch must be at least %s, the first punch that knows it, got %q", firstWithMinimum, *header.Minimum)
	}
	if version, ok := parseRelease(running); ok && slices.Compare(version, minimum) < 0 {
		return NeedsPunch{Minimum: *header.Minimum, Running: running}
	}
	return nil
}

var releasePattern = regexp.MustCompile(`^(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})\.(0|[1-9]\d{0,8})$`)

// parseRelease returns the numbers in the version of a release of punch. It is not ok
// for anything else, such as the version of a development build.
func parseRelease(version string) (numbers []int, ok bool) {
	match := releasePattern.FindStringSubmatch(version)
	if match == nil {
		return nil, false
	}
	for _, digits := range match[1:] {
		n, _ := strconv.Atoi(digits)
		numbers = append(numbers, n)
	}
	return numbers, true
}
