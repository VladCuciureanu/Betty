package drivers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"time"

	protocol "github.com/vladcuciureanu/betty/driver"
	"github.com/vladcuciureanu/betty/internal/domain"
)

// catalog is the installed drivers and their files: where each driver comes
// from, its manifest and executable, its private storage, and the lock that
// keeps concurrent bt commands from losing each other's changes.
type catalog struct {
	root          string
	bundled       string
	systemBundled string

	manifestsMu sync.Mutex
	manifests   map[string]cachedManifest
}

func (c *catalog) Install(ctx context.Context, source string) (_ protocol.Manifest, err error) {
	defer func() { err = fileError(err) }()
	manifest, err := readManifest(ctx, source)
	if err != nil {
		return manifest, err
	}
	if err := validateManifest(manifest); err != nil {
		return manifest, err
	}
	// Refuse an ID that any source already provides. A user-installed driver
	// takes precedence, so installing a second copy would silently shadow a
	// bundled or package-managed driver and inherit its private storage.
	available, err := c.List()
	if err != nil {
		return manifest, err
	}
	for _, item := range available {
		if item.ID == manifest.ID {
			return manifest, domain.NewError(domain.CodeUsage, "driver %s is already installed", manifest.ID)
		}
	}
	unlock, err := c.lock()
	if err != nil {
		return manifest, err
	}
	defer unlock()
	// Checked again under the lock: a concurrent install may have finished.
	dir := filepath.Join(c.root, safeID(manifest.ID))
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
		return manifest, domain.NewError(domain.CodeUsage, "driver %s is already installed", manifest.ID)
	}
	return manifest, c.place(manifest, source, dir)
}

// Upgrade replaces a user-installed driver with the executable at source,
// which must report the same ID. The driver's private storage is kept.
// Bundled and package-managed drivers are upgraded by their installer.
func (c *catalog) Upgrade(ctx context.Context, source string) (_ protocol.Manifest, err error) {
	defer func() { err = fileError(err) }()
	manifest, err := readManifest(ctx, source)
	if err != nil {
		return manifest, err
	}
	if err := validateManifest(manifest); err != nil {
		return manifest, err
	}
	unlock, err := c.lock()
	if err != nil {
		return manifest, err
	}
	defer unlock()
	dir := filepath.Join(c.root, safeID(manifest.ID))
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err != nil {
		for _, item := range mustList(c) {
			if item.ID == manifest.ID {
				return manifest, domain.NewError(domain.CodeUnsupported, "driver %s is bundled with Betty or managed by a package manager; upgrade it with that installer", manifest.ID)
			}
		}
		return manifest, domain.NewError(domain.CodeNotFound, "driver %s is not installed", manifest.ID)
	}
	return manifest, c.place(manifest, source, dir)
}

// place copies the executable at source and its manifest into dir, replacing
// what is there but leaving the driver's storage alone. The caller holds the
// lock.
func (c *catalog) place(manifest protocol.Manifest, source, dir string) error {
	temp, err := os.MkdirTemp(c.root, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	target := filepath.Join(temp, executableName())
	if err := copyExecutable(source, target); err != nil {
		return err
	}
	bytes, _ := json.MarshalIndent(manifest, "", "  ")
	if err := os.WriteFile(filepath.Join(temp, "manifest.json"), append(bytes, '\n'), 0o644); err != nil {
		return err
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		return os.Rename(temp, dir)
	}
	// The directory exists: it holds storage, and for an upgrade the old
	// driver. Replace the executable, then the manifest that names it.
	if err := os.Rename(target, filepath.Join(dir, executableName())); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(temp, "manifest.json"), filepath.Join(dir, "manifest.json")); err != nil {
		return err
	}
	return nil
}

func (c *catalog) Remove(id string) (err error) {
	defer func() { err = fileError(err) }()
	path := filepath.Join(c.root, safeID(id))
	if _, err := os.Stat(filepath.Join(path, "manifest.json")); err == nil {
		unlock, err := c.lock()
		if err != nil {
			return err
		}
		defer unlock()
		return os.RemoveAll(path)
	}
	for _, root := range c.bundledRoots() {
		if _, err := os.Stat(filepath.Join(root, safeID(id), "manifest.json")); err == nil {
			return domain.NewError(domain.CodeUnsupported, "driver %q is bundled with Betty and is removed by the application installer", id)
		}
	}
	if executable, ok := officialPathDrivers()[id]; ok {
		if _, err := exec.LookPath(executable); err == nil {
			return domain.NewError(domain.CodeUnsupported, "driver %q is managed by the system package manager", id)
		}
	}
	return domain.NewError(domain.CodeNotFound, "driver %q is not installed", id)
}

// pathManifest returns the valid manifest of the driver executable at
// path. Running "--manifest" starts a process, so the answer is kept until
// the file changes.
func (c *catalog) pathManifest(path string) (protocol.Manifest, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return protocol.Manifest{}, false
	}
	c.manifestsMu.Lock()
	cached, ok := c.manifests[path]
	c.manifestsMu.Unlock()
	if ok && cached.modTime.Equal(info.ModTime()) && cached.size == info.Size() {
		return cached.manifest, cached.valid
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	item, err := readManifest(ctx, path)
	late := err != nil && ctx.Err() != nil
	cancel()
	if late {
		// A slow start says nothing about the file, so ask again next time.
		return protocol.Manifest{}, false
	}
	cached = cachedManifest{modTime: info.ModTime(), size: info.Size(), manifest: item, valid: err == nil && validateManifest(item) == nil}
	c.manifestsMu.Lock()
	if c.manifests == nil {
		c.manifests = map[string]cachedManifest{}
	}
	c.manifests[path] = cached
	c.manifestsMu.Unlock()
	return cached.manifest, cached.valid
}

// cachedManifest is a driver executable's manifest as of one version of
// the file.
type cachedManifest struct {
	modTime  time.Time
	size     int64
	manifest protocol.Manifest
	valid    bool
}

func (c *catalog) List() (_ []protocol.Manifest, err error) {
	defer func() { err = fileError(err) }()
	byID := map[string]protocol.Manifest{}
	for _, root := range append(c.bundledRoots(), c.root) {
		if root == "" {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			bytes, e := os.ReadFile(filepath.Join(root, entry.Name(), "manifest.json"))
			if e != nil {
				continue
			}
			var item protocol.Manifest
			if json.Unmarshal(bytes, &item) == nil {
				byID[item.ID] = item
			}
		}
	}
	for id, executable := range officialPathDrivers() {
		path, err := exec.LookPath(executable)
		if err != nil {
			continue
		}
		if item, ok := c.pathManifest(path); ok && item.ID == id {
			if _, exists := byID[id]; !exists {
				byID[id] = item
			}
		}
	}
	out := make([]protocol.Manifest, 0, len(byID))
	for _, item := range byID {
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (c *catalog) installed(id string) bool {
	for _, item := range mustList(c) {
		if item.ID == id {
			return true
		}
	}
	return false
}

func mustList(c *catalog) []protocol.Manifest { items, _ := c.List(); return items }

// fileError gives a file-system failure the code a person can act on. A
// domain.Error passes through unchanged.
func fileError(err error) error {
	var typed *domain.Error
	if err == nil || errors.As(err, &typed) {
		return err
	}
	var e *domain.Error
	switch {
	case errors.Is(err, fs.ErrNotExist):
		e = domain.NewError(domain.CodeUsage, "%s", pathMessage(err, "does not exist"))
	case errors.Is(err, fs.ErrExist):
		e = domain.NewError(domain.CodeUsage, "%s", pathMessage(err, "already exists"))
	case errors.Is(err, fs.ErrPermission):
		e = domain.NewError(domain.CodePermission, "%s", pathMessage(err, "is not accessible: permission denied"))
	default:
		e = domain.NewError(domain.CodeInternal, "%v", err)
	}
	e.Cause = err
	return e
}

// pathMessage names the file err is about, followed by problem.
func pathMessage(err error, problem string) string {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Path + " " + problem
	}
	var linkErr *os.LinkError
	if errors.As(err, &linkErr) {
		return linkErr.New + " " + problem
	}
	return err.Error()
}

func validateManifest(m protocol.Manifest) error {
	if m.Protocol != protocol.Version {
		return domain.NewError(domain.CodeUnsupported, "driver uses protocol %d; Betty supports %d", m.Protocol, protocol.Version)
	}
	if !protocol.ValidID(m.ID) {
		return domain.NewError(domain.CodeUsage, "invalid driver ID")
	}
	if m.Match != nil {
		for _, uuid := range m.Match.ServiceUUIDs {
			if !validUUID(uuid) {
				return domain.NewError(domain.CodeUsage, "invalid service UUID %q in the manifest's match hints", uuid)
			}
		}
	}
	return nil
}

func safeID(id string) string { return base64.RawURLEncoding.EncodeToString([]byte(id)) }

func executableName() string {
	if runtime.GOOS == "windows" {
		return "driver.exe"
	}
	return "driver"
}

func bundledDriverRoot() string {
	if root := os.Getenv("BETTY_BUNDLED_DRIVER_DIR"); root != "" {
		return root
	}
	executable, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(executable), "drivers")
}

func (c *catalog) driverPath(id string) string {
	user := filepath.Join(c.root, safeID(id), executableName())
	if _, err := os.Stat(user); err == nil {
		return user
	}
	for _, root := range c.bundledRoots() {
		path := filepath.Join(root, safeID(id), executableName())
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	if executable, ok := officialPathDrivers()[id]; ok {
		if path, err := exec.LookPath(executable); err == nil {
			return path
		}
	}
	return filepath.Join(c.bundled, safeID(id), executableName())
}

func officialPathDrivers() map[string]string {
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	return map[string]string{
		"official/apple-audio":             "bt-driver-apple-audio" + suffix,
		"official/sony-headphones":         "bt-driver-sony" + suffix,
		"official/playstation-controllers": "bt-driver-playstation" + suffix,
	}
}

func (c *catalog) bundledRoots() []string {
	var roots []string
	if c.bundled != "" {
		roots = append(roots, c.bundled)
	}
	if c.systemBundled != "" && c.systemBundled != c.bundled {
		roots = append(roots, c.systemBundled)
	}
	return roots
}

func copyExecutable(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
