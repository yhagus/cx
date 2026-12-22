package cli

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/yhagus/cx/internal/preferences"
)

func fallbackCommand(args []string) error {
	if len(args) < 1 || len(args) > 2 || args[0] != "threshold" {
		return errors.New("usage: cx fallback threshold [0-80]")
	}
	if len(args) == 1 {
		s, err := load()
		if err != nil {
			return err
		}
		fmt.Printf("%d%%\n", s.prefs.Fallback.Threshold)
		return nil
	}
	n, err := strconv.Atoi(args[1])
	if err != nil {
		return errors.New("expected a whole percentage from 0 to 80")
	}
	root, err := base()
	if err != nil {
		return err
	}
	if err := preferences.SetThreshold(root, n); err != nil {
		return err
	}
	fmt.Printf("Fallback threshold saved at %d%% remaining. Applies to new sessions.\n", n)
	return nil
}
