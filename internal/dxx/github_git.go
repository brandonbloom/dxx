package dxx

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// populateGitHub uses Git only when a validated archive redirect cannot be
// retrieved without credentials. The token is supplied through a temporary
// askpass helper rather than a command argument, URL, or cache record.
func populateGitHub(ctx context.Context, target Target, revision, destination, token string) error {
	helper := filepath.Join(filepath.Dir(destination), "git-askpass")
	contents := "#!/bin/sh\ncase \"$1\" in\n  *Username*) printf '%s\\n' x-access-token ;;\n  *) printf '%s\\n' \"$DXX_GIT_ASKPASS_TOKEN\" ;;\nesac\n"
	if err := os.WriteFile(helper, []byte(contents), 0o700); err != nil {
		return fmt.Errorf("create Git credential helper: %w", err)
	}
	defer os.Remove(helper)
	environment := withoutAcquisitionCredentials(os.Environ())
	environment = append(environment,
		"DXX_GIT_ASKPASS_TOKEN="+token,
		"GIT_ASKPASS="+helper,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
	)
	remote := "https://github.com/" + target.Owner + "/" + target.Repository + ".git"
	return populateGitRemote(ctx, remote, revision, destination, environment)
}
