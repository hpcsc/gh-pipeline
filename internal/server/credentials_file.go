package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/hpcsc/gh-pipeline/internal/github"
)

type credentialsFile struct {
	path string
}

func newCredentialsFile(dataFolder string) credentialsFile {
	return credentialsFile{path: filepath.Join(dataFolder, "app.json")}
}

func (c credentialsFile) exists() (bool, error) {
	_, err := os.Lstat(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("the server cannot check the credentials file %s: %w", c.path, err)
	}
	return true, nil
}

func (c credentialsFile) read() (*github.App, error) {
	info, err := os.Stat(c.path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the credentials file %s: %w", c.path, err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("the group or other users can open the credentials file %s: give it mode 0600, for example with chmod 600 %s", c.path, c.path)
	}

	content, err := os.ReadFile(c.path)
	if err != nil {
		return nil, fmt.Errorf("the server cannot read the credentials file %s: %w", c.path, err)
	}
	var app github.App
	if err := json.Unmarshal(content, &app); err != nil || !app.HasAllCredentials() {
		return nil, fmt.Errorf("the credentials file %s does not hold a whole set of credentials of a GitHub App: delete the file and the App on GitHub, and start the setup again", c.path)
	}
	return &app, nil
}

func (c credentialsFile) write(app github.App) error {
	encoded, err := json.Marshal(app)
	if err != nil {
		return fmt.Errorf("the server cannot write the credentials file %s: %w", c.path, err)
	}

	temp, err := os.CreateTemp(filepath.Dir(c.path), "."+filepath.Base(c.path)+"-")
	if err != nil {
		return fmt.Errorf("the server cannot write the credentials file %s: %w", c.path, err)
	}
	defer func() { _ = os.Remove(temp.Name()) }()

	_, writeErr := temp.Write(encoded)
	if err := errors.Join(writeErr, temp.Sync(), temp.Close()); err != nil {
		return fmt.Errorf("the server cannot write the credentials file %s: %w", c.path, err)
	}
	if err := os.Link(temp.Name(), c.path); err != nil {
		return fmt.Errorf("the server cannot write the credentials file %s: %w", c.path, err)
	}

	if folder, err := os.Open(filepath.Dir(c.path)); err == nil {
		_ = folder.Sync()
		_ = folder.Close()
	}
	return nil
}
