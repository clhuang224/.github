package dependabot

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/clhuang224/.github/templates"
)

func Sync(repo string, check bool) (bool, error) {
	info, err := os.Stat(repo)
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errors.New("expected a directory")
	}
	dir := filepath.Join(repo, ".github")
	path, mode, err := configPath(dir)
	if err != nil {
		return false, err
	}
	result := templates.Dependabot
	create := path == ""
	if create {
		path = filepath.Join(dir, "dependabot.yml")
	} else {
		source, err := os.ReadFile(path)
		if err != nil {
			return false, err
		}
		result, err = merge(source)
		if err != nil {
			return false, err
		}
		if bytes.Equal(source, result) {
			return false, nil
		}
	}
	if check {
		return true, nil
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return false, err
	}
	if err := writeAtomic(path, result, mode, create); err != nil {
		return false, err
	}
	return true, nil
}

func configPath(dir string) (string, os.FileMode, error) {
	if info, err := os.Lstat(dir); err != nil && !os.IsNotExist(err) {
		return "", 0, err
	} else if err == nil && !info.IsDir() {
		return "", 0, errors.New("expected .github to be a directory")
	}
	var path string
	mode := os.FileMode(0644)
	for _, name := range []string{"dependabot.yml", "dependabot.yaml"} {
		candidate := filepath.Join(dir, name)
		info, err := os.Lstat(candidate)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", 0, err
		}
		if !info.Mode().IsRegular() {
			return "", 0, fmt.Errorf("expected a regular file: %s", candidate)
		}
		if path != "" {
			return "", 0, errors.New("found both dependabot.yml and dependabot.yaml")
		}
		path = candidate
		mode = info.Mode().Perm()
	}
	return path, mode, nil
}

func writeAtomic(path string, data []byte, mode os.FileMode, create bool) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".dependabot-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if create {
		// A hard link publishes the finished file only if the name is free.
		return os.Link(tmp.Name(), path)
	}
	return os.Rename(tmp.Name(), path)
}
