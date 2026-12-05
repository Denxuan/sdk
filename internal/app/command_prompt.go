package app

import (
	"fmt"
	"io"
	"strings"

	"github.com/Denxuan/sdk/internal/model"
	"github.com/Denxuan/sdk/internal/store"
)

func prompt(stateStore *store.Store, args []string, out io.Writer) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: sdk prompt")
	}
	state, err := stateStore.Load()
	if err != nil {
		return err
	}
	targets, _, err := environmentTargets(stateStore, state, true)
	if err != nil {
		return err
	}
	parts := make([]string, 0, len(targets))
	for _, tool := range model.Tools() {
		target, found := targets[tool]
		if !found || target.Version == "" {
			continue
		}
		parts = append(parts, string(tool)+" "+target.Version)
	}
	if len(parts) == 0 {
		return nil
	}
	_, _ = fmt.Fprintln(out, strings.Join(parts, " "))
	return nil
}
