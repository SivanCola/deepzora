package service

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/SivanCola/deepzora/internal/boot"
	"github.com/SivanCola/deepzora/internal/config"
	"github.com/SivanCola/deepzora/internal/control"
	"github.com/SivanCola/deepzora/internal/proc"
	"github.com/SivanCola/deepzora/internal/tool/builtin"
)

func (a *App) presentedPathForTab(tabID, toolCallID, requested string) (string, error) {
	result := a.ToolResultForTab(tabID, toolCallID)
	if !presentedFileDeclared(result, requested) {
		return "", os.ErrPermission
	}
	root, _, found := a.workspaceTargetForTab(tabID)
	if !found {
		return "", os.ErrPermission
	}
	declared := requested
	var resolved string
	if path, ok, err := a.workspaceOrExternalPathForTab(tabID, declared); err == nil && ok {
		resolved = path
	} else {
		if !filepath.IsAbs(declared) {
			return "", os.ErrPermission
		}
		resolved = filepath.Clean(declared)
	}
	resolved, err := validatePresentedReadPath(resolved)
	if err != nil {
		return "", err
	}
	if !readPolicyAllowsPath(root, resolved) {
		return "", os.ErrPermission
	}
	return resolved, nil
}

func readPolicyAllowsPath(workspaceRoot, resolved string) bool {
	cfg, err := config.LoadForRootWithoutCredentialsReadOnly(workspaceRoot)
	if err != nil {
		return false
	}
	return !builtin.ReadPathForbidden(boot.RuntimeForbidReadRootsWithPolicy(cfg, workspaceRoot, desktopSecretPolicy(cfg)), resolved)
}

func validatePresentedReadPath(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return "", os.ErrInvalid
	}
	return path, nil
}

func presentedFileDeclared(result *control.ToolResultData, requested string) bool {
	if result == nil || result.Name != "present" || strings.TrimSpace(requested) == "" {
		return false
	}
	for _, file := range result.PresentedFiles {
		if file.Path == requested {
			return true
		}
	}
	return false
}

// ReadPresentedFileForTab resolves a resource through the trusted metadata of
// the built-in present call. This permits an explicitly declared absolute file
// without turning the generic workspace reader into an arbitrary-path API.
func (a *App) ReadPresentedFileForTab(tabID, toolCallID, path string) FilePreview {
	resolved, err := a.presentedPathForTab(tabID, toolCallID, path)
	if err != nil {
		return FilePreview{Path: path, Err: err.Error()}
	}
	return a.readFilePathForTab(tabID, path, resolved, false)
}

func (a *App) ReadPresentedFileSourceForTab(tabID, toolCallID, path string) FilePreview {
	resolved, err := a.presentedPathForTab(tabID, toolCallID, path)
	if err != nil {
		return FilePreview{Path: path, Err: err.Error()}
	}
	return a.readFilePathForTab(tabID, path, resolved, true)
}

// ReadPresentedTextPageForTab appends a bounded UTF-8 page to a trusted
// present preview. The expected version prevents a reader from joining bytes
// from two revisions when the file changes between requests.
func (a *App) ReadPresentedTextPageForTab(tabID, toolCallID, path string, offset int64, expectedVersion string) (PresentedTextPage, error) {
	resolved, err := a.presentedPathForTab(tabID, toolCallID, path)
	if err != nil {
		return PresentedTextPage{}, err
	}
	return readPresentedTextPage(resolved, path, offset, expectedVersion)
}

func readPresentedTextPage(resolved, displayPath string, offset int64, expectedVersion string) (PresentedTextPage, error) {
	f, err := os.Open(resolved)
	if err != nil {
		return PresentedTextPage{}, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return PresentedTextPage{}, err
	}
	current, err := os.Lstat(resolved)
	if err != nil || current.Mode()&os.ModeSymlink != 0 || !os.SameFile(info, current) {
		return PresentedTextPage{}, os.ErrPermission
	}
	version := workspaceFileVersion(info)
	if expectedVersion == "" || expectedVersion != version {
		return PresentedTextPage{}, fmt.Errorf("file changed; reload before loading more")
	}
	if offset < 0 || offset > info.Size() {
		return PresentedTextPage{}, os.ErrInvalid
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return PresentedTextPage{}, err
	}
	buf := make([]byte, presentedTextPageLimit+utf8.UTFMax)
	n, readErr := f.Read(buf)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return PresentedTextPage{}, readErr
	}
	data := buf[:n]
	if len(data) > presentedTextPageLimit {
		data = trimUTF8PartialSuffix(data[:presentedTextPageLimit])
	}
	if bytes.Contains(data, []byte{0}) || !utf8.Valid(data) {
		return PresentedTextPage{}, fmt.Errorf("additional pages require UTF-8 text")
	}
	next := offset + int64(len(data))
	if next == offset && next < info.Size() {
		return PresentedTextPage{}, fmt.Errorf("could not advance text page")
	}
	after, err := f.Stat()
	if err != nil || workspaceFileVersion(after) != version {
		return PresentedTextPage{}, fmt.Errorf("file changed; reload before loading more")
	}
	return PresentedTextPage{
		Path: displayPath, Body: string(data), Offset: offset, NextOffset: next,
		Size: info.Size(), HasMore: next < info.Size(), Version: version,
	}, nil
}

// CreateWorkspaceBrowserPreviewForTab returns a loopback-only URL for a
// validated preview resource. The browser never receives file:// or the app's
// privileged resource origin.
func (a *App) CreateWorkspaceBrowserPreviewForTab(tabID, rel string) (string, error) {
	if err := a.requireBrowserModule(); err != nil {
		return "", err
	}
	preview := a.ReadFileForTab(tabID, rel)
	if preview.Err != "" {
		return "", errors.New(preview.Err)
	}
	if preview.URL == "" {
		return "", errors.New("this file type cannot be opened in the built-in browser")
	}
	origin, err := a.ensureWorkspacePreviewOrigin()
	if err != nil {
		return "", err
	}
	a.extendWorkspaceBrowserPreviewToken(preview.URL)
	return origin + preview.URL, nil
}

func (a *App) CreatePresentedBrowserPreviewForTab(tabID, toolCallID, path string) (string, error) {
	if err := a.requireBrowserModule(); err != nil {
		return "", err
	}
	preview := a.ReadPresentedFileForTab(tabID, toolCallID, path)
	if preview.Err != "" {
		return "", errors.New(preview.Err)
	}
	if preview.URL == "" {
		return "", errors.New("this file type cannot be opened in the built-in browser")
	}
	origin, err := a.ensureWorkspacePreviewOrigin()
	if err != nil {
		return "", err
	}
	a.extendWorkspaceBrowserPreviewToken(preview.URL)
	return origin + preview.URL, nil
}

func (a *App) extendWorkspaceBrowserPreviewToken(resourceURL string) {
	const prefix = "/__deepzora_workspace_media/"
	trimmed := strings.TrimPrefix(resourceURL, prefix)
	if trimmed == resourceURL {
		return
	}
	token := strings.SplitN(trimmed, "/", 2)[0]
	if token != "" {
		a.ensureMediaTokenStore().extend(token, 2*time.Hour)
	}
}

// RevokeWorkspaceBrowserPreview drops the file binding and invalidates only
// URLs minted by this app's unprivileged preview origin. Browser tab close
// calls this best-effort.
func (a *App) RevokeWorkspaceBrowserPreview(rawURL string) {
	a.releaseFileBrowserPreviewURL(rawURL)
	a.revokeWorkspaceBrowserPreview(rawURL)
}

func (a *App) revokeWorkspaceBrowserPreview(rawURL string) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return
	}
	a.mu.RLock()
	p := a.presentPreview
	a.mu.RUnlock()
	if p == nil {
		return
	}
	p.mu.Lock()
	origin := p.origin
	p.mu.Unlock()
	if origin == "" || u.Scheme+"://"+u.Host != origin {
		return
	}
	a.revokeWorkspaceMediaPath(u.Path)
}

// RevokeWorkspaceMediaPreview releases a relative resource capability used by
// the document workspace when its renderer unmounts or changes files.
func (a *App) RevokeWorkspaceMediaPreview(resourceURL string) {
	u, err := url.Parse(resourceURL)
	if err != nil || u.Scheme != "" || u.Host != "" {
		return
	}
	a.revokeWorkspaceMediaPath(u.Path)
}

func (a *App) revokeWorkspaceMediaPath(resourcePath string) {
	const prefix = "/__deepzora_workspace_media/"
	trimmed := strings.TrimPrefix(resourcePath, prefix)
	if trimmed == resourcePath {
		return
	}
	if token := strings.SplitN(trimmed, "/", 2)[0]; token != "" {
		a.ensureMediaTokenStore().revoke(token)
	}
}

func (a *App) OpenPresentedPathForTab(tabID, toolCallID, path string) error {
	resolved, err := a.presentedPathForTab(tabID, toolCallID, path)
	if err != nil {
		return err
	}
	return openWorkspacePath(resolved)
}

// ResolvePresentedPathForTab returns the source host's absolute path only
// after revalidating the trusted present result and the current read policy.
func (a *App) ResolvePresentedPathForTab(tabID, toolCallID, path string) (string, error) {
	return a.presentedPathForTab(tabID, toolCallID, path)
}

func (a *App) RevealPresentedPathForTab(tabID, toolCallID, path string) error {
	resolved, err := a.presentedPathForTab(tabID, toolCallID, path)
	if err != nil {
		return err
	}
	return revealPath(resolved)
}

func (a *App) SavePresentedPathAsForTab(tabID, toolCallID, path string) (string, error) {
	resolved, err := a.presentedPathForTab(tabID, toolCallID, path)
	if err != nil {
		return "", err
	}
	return a.SaveLocalPathAs(resolved)
}

// OpenWorkspacePathForTab opens a path resolved against the requested tab.
func (a *App) OpenWorkspacePathForTab(tabID, rel string) error {
	path, ok, err := a.workspaceOrExternalPathForTab(tabID, rel)
	if err != nil || !ok {
		return os.ErrInvalid
	}
	return openWorkspacePath(path)
}

// RevealWorkspacePathForTab reveals a path resolved against the requested tab.
func (a *App) RevealWorkspacePathForTab(tabID, rel string) error {
	path, ok, err := a.workspaceOrExternalPathForTab(tabID, rel)
	if err != nil || !ok {
		return os.ErrInvalid
	}
	return revealPath(path)
}

// SaveWorkspacePathAsForTab copies a session-scoped workspace or authorized
// external file to a destination chosen by the user.
func (a *App) SaveWorkspacePathAsForTab(tabID, rel string) (string, error) {
	path, ok, err := a.workspaceOrExternalPathForTab(tabID, rel)
	if err != nil || !ok {
		return "", os.ErrInvalid
	}
	return a.SaveLocalPathAs(path)
}

// RevealPath shows an arbitrary absolute path in the native file manager.
func (a *App) RevealPath(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return os.ErrInvalid
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return revealPath(path)
}

var revealPath = defaultRevealPath

func defaultRevealPath(path string) error {
	switch goruntime.GOOS {
	case "darwin":
		return proc.VisibleCommand("open", "-R", path).Start()
	case "windows":
		// explorer.exe lives in %SystemRoot%, which isn't always on PATH (the
		// launch environment can strip it), so resolve it directly rather than
		// relying on a PATH lookup.
		explorer := "explorer.exe"
		root := os.Getenv("SystemRoot")
		if root == "" {
			root = os.Getenv("windir")
		}
		if root != "" {
			explorer = filepath.Join(root, "explorer.exe")
		}
		return proc.VisibleCommand(explorer, "/select,", path).Start()
	default:
		dir := path
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			dir = filepath.Dir(path)
		}
		return proc.VisibleCommand("xdg-open", dir).Start()
	}
}
