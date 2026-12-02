package ssh

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"

	"desk/internal/fsx"
)

type FileStore struct{ Path string }

func (f FileStore) Load() ([]Host, error) {
	data, err := os.ReadFile(f.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return []Host{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read ssh hosts: %w", err)
	}
	hosts := []Host{}
	if err := json.Unmarshal(data, &hosts); err != nil {
		return nil, fmt.Errorf("parse ssh hosts: %w", err)
	}
	return hosts, nil
}

func (f FileStore) Save(hosts []Host) error {
	data, err := json.MarshalIndent(hosts, "", "  ")
	if err != nil {
		return fmt.Errorf("encode ssh hosts: %w", err)
	}
	return fsx.WriteAtomic(f.Path, data, 0o600)
}
