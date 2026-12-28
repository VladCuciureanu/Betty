package drivers

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// A driver's private storage: string values by key, kept in its directory
// and moved between machines with export and import.

// Driver storage limits, shared by host calls and state import.
const (
	maxStorageKeys  = 256
	maxStorageValue = 64 << 10
	maxStorageBytes = 1 << 20
)

// ExportState writes an installed driver's opaque namespaced state for transfer
// to another Betty installation. The destination is always user-readable only.
func (c *catalog) ExportState(id, destination string) (err error) {
	defer func() { err = fileError(err) }()
	if !c.installed(id) {
		return domain.NewError(domain.CodeNotFound, "driver %q is not installed", id)
	}
	values, err := c.readStorage(id)
	if err != nil {
		return err
	}
	bytes, err := json.MarshalIndent(values, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return err
	}
	_, writeErr := file.Write(append(bytes, '\n'))
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// ImportState replaces an installed driver's opaque state with a previously
// exported file after validating the same storage limits used for host calls.
func (c *catalog) ImportState(id, source string) (err error) {
	defer func() { err = fileError(err) }()
	if !c.installed(id) {
		return domain.NewError(domain.CodeNotFound, "driver %q is not installed", id)
	}
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	bytes, err := io.ReadAll(io.LimitReader(file, maxStorageBytes+1))
	if err != nil {
		return err
	}
	if len(bytes) > maxStorageBytes {
		return domain.NewError(domain.CodeUsage, "driver state exceeds 1 MiB")
	}
	values := map[string]string{}
	if err := json.Unmarshal(bytes, &values); err != nil {
		return domain.NewError(domain.CodeUsage, "invalid driver state: %v", err)
	}
	if values == nil {
		return domain.NewError(domain.CodeUsage, "invalid driver state: null")
	}
	if len(values) > maxStorageKeys {
		return domain.NewError(domain.CodeUsage, "driver state has more than %d keys", maxStorageKeys)
	}
	for key, value := range values {
		if err := validateStorageKey(key); err != nil {
			return err
		}
		if len(value) > maxStorageValue {
			return domain.NewError(domain.CodeUsage, "stored value for %q exceeds 64 KiB", key)
		}
	}
	unlock, err := c.lock()
	if err != nil {
		return err
	}
	defer unlock()
	return c.writeStorage(id, values)
}

func (c *catalog) storageGet(driver protocol.Manifest, key string) (string, bool, error) {
	if err := validateStorageKey(key); err != nil {
		return "", false, err
	}
	values, err := c.readStorage(driver.ID)
	if err != nil {
		return "", false, err
	}
	value, ok := values[key]
	return value, ok, nil
}

func (c *catalog) storageSet(driver protocol.Manifest, key, value string) error {
	if err := validateStorageKey(key); err != nil {
		return err
	}
	if len(value) > maxStorageValue {
		return domain.NewError(domain.CodeUsage, "stored value exceeds 64 KiB")
	}
	unlock, err := c.lock()
	if err != nil {
		return err
	}
	defer unlock()
	values, err := c.readStorage(driver.ID)
	if err != nil {
		return err
	}
	if _, exists := values[key]; !exists && len(values) >= maxStorageKeys {
		return domain.NewError(domain.CodeUsage, "driver storage is limited to %d keys", maxStorageKeys)
	}
	values[key] = value
	bytes, err := json.Marshal(values)
	if err != nil {
		return err
	}
	if len(bytes) > maxStorageBytes {
		return domain.NewError(domain.CodeUsage, "driver storage is limited to 1 MiB")
	}
	return c.writeStorage(driver.ID, values)
}

func (c *catalog) writeStorage(driverID string, values map[string]string) error {
	bytes, err := json.Marshal(values)
	if err != nil {
		return err
	}
	dir := filepath.Join(c.root, safeID(driverID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, ".storage-")
	if err != nil {
		return err
	}
	name := temp.Name()
	defer os.Remove(name)
	if _, err = temp.Write(bytes); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Chmod(0o600); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	return os.Rename(name, filepath.Join(dir, "storage.json"))
}

func (c *catalog) readStorage(driverID string) (map[string]string, error) {
	values := map[string]string{}
	bytes, err := os.ReadFile(filepath.Join(c.root, safeID(driverID), "storage.json"))
	if os.IsNotExist(err) {
		return values, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(bytes, &values); err != nil {
		return nil, domain.NewError(domain.CodeInternal, "driver %s's storage is corrupt; reset it with bt driver import-state: %v", driverID, err)
	}
	if values == nil {
		// The file holds null, which earlier versions could import.
		values = map[string]string{}
	}
	return values, nil
}

var storageKeyPattern = regexp.MustCompile(`^[a-zA-Z0-9._/-]+$`)

func validateStorageKey(key string) error {
	if len(key) < 1 || len(key) > 128 || !storageKeyPattern.MatchString(key) {
		return domain.NewError(domain.CodeUsage, "invalid storage key")
	}
	return nil
}
