package config

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Secret resolves a secret named by a key pair in a config file:
// <name>_file, a path relative to the data folder (conventionally
// secrets/<name>) that group and others must not be able to read, or
// <name>_env, the name of an environment variable. Exactly one must be set.
// Trailing line breaks are trimmed from a file's content.
func Secret(dataDir, name, file, env string) (string, error) {
	file, env = strings.TrimSpace(file), strings.TrimSpace(env)
	switch {
	case file != "" && env != "":
		return "", fmt.Errorf("%s_file and %s_env: set only one", name, name)
	case file != "":
		return secretFile(dataDir, name, file)
	case env != "":
		v := os.Getenv(env)
		if v == "" {
			return "", fmt.Errorf("%s_env: environment variable %s is not set", name, env)
		}
		return v, nil
	default:
		return "", fmt.Errorf("%s_file or %s_env: one must be set", name, name)
	}
}

func secretFile(dataDir, name, file string) (string, error) {
	key := name + "_file"
	if filepath.IsAbs(file) {
		return "", fmt.Errorf("%s: must be relative to the data folder, like \"secrets/%s\"", key, name)
	}
	if !filepath.IsLocal(file) {
		return "", fmt.Errorf("%s: must stay inside the data folder, like \"secrets/%s\"", key, name)
	}
	// Open through the data folder as a root: a symlink in the path that
	// leads outside it is refused, where a check of the name alone is not.
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return "", fmt.Errorf("%s: %v", key, err)
	}
	defer root.Close()
	f, err := root.Open(file)
	if err != nil {
		if strings.Contains(err.Error(), "escapes") {
			return "", fmt.Errorf("%s: %s leads outside the data folder", key, file)
		}
		return "", fmt.Errorf("%s: %v", key, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("%s: %v", key, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s: %s is not a regular file", key, file)
	}
	if info.Mode().Perm()&0o044 != 0 {
		return "", fmt.Errorf("%s: %s is readable by group or others; run chmod 600 on it", key, file)
	}
	data, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return "", fmt.Errorf("%s: %v", key, err)
	}
	v := strings.TrimRight(string(data), "\r\n")
	if v == "" {
		return "", fmt.Errorf("%s: %s is empty", key, file)
	}
	return v, nil
}
