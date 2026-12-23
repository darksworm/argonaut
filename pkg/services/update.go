package services

import (
	"archive/tar"
	"bufio"
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	cblog "github.com/charmbracelet/log"
	"github.com/darksworm/argonaut/pkg/model"
)

type GitHubRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Size               int64  `json:"size"`
	} `json:"assets"`
}

type UpdateService interface {
	CheckForUpdates(currentVersion string) (*model.UpdateInfo, error)

	DetectInstallMethod() model.InstallMethod

	DownloadAndReplace(updateInfo *model.UpdateInfo) error

	RestartApplication() error
}

type UpdateServiceImpl struct {
	httpClient       *http.Client
	githubRepo       string
	checkIntervalMin int
}

type UpdateServiceConfig struct {
	HTTPClient       *http.Client
	GitHubRepo       string
	CheckIntervalMin int
}

func NewUpdateService(config UpdateServiceConfig) UpdateService {
	httpClient := config.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}

	githubRepo := config.GitHubRepo
	if githubRepo == "" {
		githubRepo = "darksworm/argonaut"
	}

	checkInterval := config.CheckIntervalMin
	if checkInterval <= 0 {
		checkInterval = 60
	}

	return &UpdateServiceImpl{
		httpClient:       httpClient,
		githubRepo:       githubRepo,
		checkIntervalMin: checkInterval,
	}
}

func (u *UpdateServiceImpl) CheckForUpdates(currentVersion string) (*model.UpdateInfo, error) {
	logger := cblog.With("component", "update")
	logger.Debug("Checking for updates", "current_version", currentVersion)

	release, err := u.fetchLatestRelease()
	if err != nil {
		return nil, err
	}

	logger.Debug("Latest release", "version", release.TagName, "published", release.PublishedAt)

	updateInfo := u.newUpdateInfo(release, currentVersion)

	if updateInfo.Available {
		u.addDownloadInfo(updateInfo, release)
	}

	logger.Info("Update check completed",
		"available", updateInfo.Available,
		"current", currentVersion,
		"latest", release.TagName,
		"install_method", updateInfo.InstallMethod)

	return updateInfo, nil
}

func (u *UpdateServiceImpl) fetchLatestRelease() (*GitHubRelease, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/releases/latest", u.githubRepo)
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("User-Agent", "argonaut-update-checker")
	resp, err := u.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch release info: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub API returned status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response body: %w", err)
	}

	var release GitHubRelease
	if err := json.Unmarshal(body, &release); err != nil {
		return nil, fmt.Errorf("failed to parse release JSON: %w", err)
	}
	return &release, nil
}

func (u *UpdateServiceImpl) newUpdateInfo(release *GitHubRelease, currentVersion string) *model.UpdateInfo {
	updateAvailable := IsVersionNewer(release.TagName, currentVersion)

	installMethod := u.DetectInstallMethod()

	return &model.UpdateInfo{
		Available:        updateAvailable,
		CurrentVersion:   currentVersion,
		LatestVersion:    release.TagName,
		PublishedAt:      release.PublishedAt,
		InstallMethod:    installMethod,
		LastChecked:      time.Now(),
		CheckIntervalMin: u.checkIntervalMin,
	}
}

func (u *UpdateServiceImpl) addDownloadInfo(updateInfo *model.UpdateInfo, release *GitHubRelease) {
	logger := cblog.With("component", "update")
	downloadURL := u.findDownloadURL(release)
	updateInfo.DownloadURL = downloadURL
	if downloadURL == "" {
		logger.Warn("No download URL found for platform", "os", runtime.GOOS, "arch", runtime.GOARCH)
		return
	}

	logger.Debug("Found download URL", "url", downloadURL)
	checksumURL, checksumSHA256, checksumErr := u.fetchAssetChecksum(release, downloadURL)
	if checksumErr != nil {
		logger.Warn("Failed to load release checksum", "err", checksumErr)
	} else if checksumSHA256 != "" {
		updateInfo.ChecksumURL = checksumURL
		updateInfo.ChecksumSHA256 = checksumSHA256
		logger.Debug("Loaded release checksum", "checksum_url", checksumURL)
	}
}

func (u *UpdateServiceImpl) DetectInstallMethod() model.InstallMethod {
	logger := cblog.With("component", "update")

	execPath, err := os.Executable()
	if err != nil {
		logger.Debug("Failed to get executable path", "err", err)
		return model.InstallMethodUnknown
	}

	logger.Debug("Detecting install method", "exec_path", execPath)

	if _, err := os.Stat("/.dockerenv"); err == nil {
		logger.Debug("Detected Docker environment")
		return model.InstallMethodDocker
	}

	if isHomebrewPath(execPath) {
		logger.Debug("Detected Homebrew installation")
		return model.InstallMethodBrew
	}

	if u.isAURInstall(execPath) {
		logger.Debug("Detected AUR/pacman installation")
		return model.InstallMethodAUR
	}

	logger.Debug("Detected manual installation")
	return model.InstallMethodManual
}

func isHomebrewPath(execPath string) bool {
	return strings.Contains(execPath, "/opt/homebrew/") ||
		strings.Contains(execPath, "/usr/local/Cellar/") ||
		strings.Contains(execPath, "/home/linuxbrew/")
}

func (u *UpdateServiceImpl) isAURInstall(execPath string) bool {
	if !strings.Contains(execPath, "/usr/bin/") || runtime.GOOS != "linux" {
		return false
	}
	if _, err := os.Stat("/var/lib/pacman/local"); err != nil {
		return false
	}
	return u.isInstalledViaPacman()
}

func (u *UpdateServiceImpl) DownloadAndReplace(updateInfo *model.UpdateInfo) error {
	if err := validateUpdateInfo(updateInfo); err != nil {
		return err
	}

	downloadData, err := u.downloadVerified(updateInfo)
	if err != nil {
		return err
	}

	execPath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("failed to get executable path: %w", err)
	}

	isArchive := strings.Contains(updateInfo.DownloadURL, ".tar.gz") || strings.Contains(updateInfo.DownloadURL, ".zip")

	if isArchive {
		return u.downloadAndExtractArchive(bytes.NewReader(downloadData), execPath, updateInfo.DownloadURL)
	} else {
		return u.downloadDirectBinary(bytes.NewReader(downloadData), execPath)
	}
}

func validateUpdateInfo(updateInfo *model.UpdateInfo) error {
	if updateInfo == nil {
		return fmt.Errorf("update info is required")
	}
	if updateInfo.DownloadURL == "" {
		return fmt.Errorf("no download URL available")
	}
	if updateInfo.ChecksumSHA256 == "" {
		return fmt.Errorf("refusing update without SHA-256 checksum metadata")
	}
	return nil
}

func (u *UpdateServiceImpl) downloadVerified(updateInfo *model.UpdateInfo) ([]byte, error) {
	logger := cblog.With("component", "update")
	logger.Info("Starting binary update",
		"from", updateInfo.CurrentVersion,
		"to", updateInfo.LatestVersion,
		"url", updateInfo.DownloadURL)

	resp, err := u.httpClient.Get(updateInfo.DownloadURL)
	if err != nil {
		return nil, fmt.Errorf("failed to download update: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("download failed with status %d", resp.StatusCode)
	}

	downloadData, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read update payload: %w", err)
	}
	if err := verifySHA256(downloadData, updateInfo.ChecksumSHA256); err != nil {
		return nil, fmt.Errorf("checksum verification failed: %w", err)
	}
	return downloadData, nil
}

func (u *UpdateServiceImpl) RestartApplication() error {
	logger := cblog.With("component", "update")
	logger.Info("Upgrade completed successfully. Please restart argonaut manually.")

	return nil
}

func IsVersionNewer(newVersion, currentVersion string) bool {
	newVersion = strings.TrimPrefix(newVersion, "v")
	currentVersion = strings.TrimPrefix(currentVersion, "v")

	if currentVersion == "dev" {
		return true
	}

	newParts := strings.Split(newVersion, ".")
	currentParts := strings.Split(currentVersion, ".")

	maxLen := len(newParts)
	if len(currentParts) > maxLen {
		maxLen = len(currentParts)
	}
	newParts = padVersionParts(newParts, maxLen)
	currentParts = padVersionParts(currentParts, maxLen)

	for i := 0; i < maxLen; i++ {
		if order := compareVersionPart(newParts[i], currentParts[i]); order != 0 {
			return order > 0
		}
	}

	return false
}

func padVersionParts(parts []string, n int) []string {
	for len(parts) < n {
		parts = append(parts, "0")
	}
	return parts
}

func compareVersionPart(newPart, currentPart string) int {
	newNum, err1 := strconv.Atoi(newPart)
	currentNum, err2 := strconv.Atoi(currentPart)

	if err1 != nil || err2 != nil {
		return strings.Compare(newPart, currentPart)
	}
	return cmp.Compare(newNum, currentNum)
}

func (u *UpdateServiceImpl) findDownloadURL(release *GitHubRelease) string {
	osName := runtime.GOOS
	archName := runtime.GOARCH

	logger := cblog.With("component", "update")
	logger.Debug("Looking for download URL", "os", osName, "arch", archName)

	if downloadURL, found := findExactAssetURL(release, osName, archName); found {
		return downloadURL
	}

	if downloadURL, found := findAliasAssetURL(release, osName, archName); found {
		return downloadURL
	}

	logger.Warn("No matching asset found", "os", osName, "arch", archName)
	return ""
}

func findExactAssetURL(release *GitHubRelease, osName, archName string) (downloadURL string, found bool) {
	logger := cblog.With("component", "update")
	for _, asset := range release.Assets {
		name := strings.ToLower(asset.Name)
		logger.Debug("Checking asset", "name", asset.Name)

		if strings.Contains(name, osName) && strings.Contains(name, archName) {
			logger.Debug("Found matching asset", "name", asset.Name, "url", asset.BrowserDownloadURL)
			return asset.BrowserDownloadURL, true
		}
	}
	return "", false
}

func findAliasAssetURL(release *GitHubRelease, osName, archName string) (downloadURL string, found bool) {
	archAliases := map[string][]string{
		"amd64": {"amd64", "x86_64", "x64"},
		"arm64": {"arm64", "aarch64", "arm_64"},
		"386":   {"386", "i386", "x86"},
	}
	aliases, ok := archAliases[archName]
	if !ok {
		return "", false
	}

	logger := cblog.With("component", "update")
	for _, asset := range release.Assets {
		name := strings.ToLower(asset.Name)
		if !strings.Contains(name, osName) {
			continue
		}
		if alias := firstContainedAlias(name, aliases); alias != "" {
			logger.Debug("Found matching asset with alias", "name", asset.Name, "alias", alias)
			return asset.BrowserDownloadURL, true
		}
	}
	return "", false
}

func firstContainedAlias(name string, aliases []string) string {
	for _, alias := range aliases {
		if strings.Contains(name, alias) {
			return alias
		}
	}
	return ""
}

func (u *UpdateServiceImpl) isInstalledViaPacman() bool {
	_, err := os.Stat("/var/lib/pacman/local")
	if err != nil {
		return false
	}

	pattern := "/var/lib/pacman/local/argonaut-*"
	matches, err := filepath.Glob(pattern)
	return err == nil && len(matches) > 0
}

func (u *UpdateServiceImpl) copyFile(src, dst string) error {
	sourceFile, err := os.Open(src)
	if err != nil {
		return err
	}
	defer sourceFile.Close()

	destFile, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer destFile.Close()

	_, err = io.Copy(destFile, sourceFile)
	if err != nil {
		return err
	}

	sourceInfo, err := sourceFile.Stat()
	if err != nil {
		return err
	}

	return os.Chmod(dst, sourceInfo.Mode())
}

func (u *UpdateServiceImpl) moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}

	if err := u.copyFile(src, dst); err != nil {
		return err
	}

	return os.Remove(src)
}

func (u *UpdateServiceImpl) downloadAndExtractArchive(reader io.Reader, execPath, downloadURL string) error {
	logger := cblog.With("component", "update")
	logger.Info("Downloading and extracting archive", "url", downloadURL)

	tempDir, err := os.MkdirTemp("", "argonaut-update-*")
	if err != nil {
		return fmt.Errorf("failed to create temp directory: %w", err)
	}
	defer os.RemoveAll(tempDir)

	if err := u.extractArchive(reader, tempDir, downloadURL); err != nil {
		return err
	}

	binaryPath, err := u.findBinaryInDir(tempDir, "argonaut")
	if err != nil {
		return fmt.Errorf("failed to find binary in archive: %w", err)
	}

	logger.Info("Found binary in archive", "path", binaryPath)

	return u.replaceBinary(binaryPath, execPath)
}

func (u *UpdateServiceImpl) extractArchive(reader io.Reader, destDir, downloadURL string) error {
	if !strings.Contains(downloadURL, ".tar.gz") {
		return fmt.Errorf("unsupported archive format: %s", downloadURL)
	}
	if err := u.extractTarGz(reader, destDir); err != nil {
		return fmt.Errorf("failed to extract tar.gz: %w", err)
	}
	return nil
}

func (u *UpdateServiceImpl) downloadDirectBinary(reader io.Reader, execPath string) error {
	logger := cblog.With("component", "update")
	logger.Info("Downloading direct binary")

	tempFile, err := os.CreateTemp(filepath.Dir(execPath), "argonaut-update-*")
	if err != nil {
		return fmt.Errorf("failed to create temp file: %w", err)
	}
	defer os.Remove(tempFile.Name())

	_, err = io.Copy(tempFile, reader)
	if err != nil {
		tempFile.Close()
		return fmt.Errorf("failed to write update to temp file: %w", err)
	}
	tempFile.Close()

	if err := os.Chmod(tempFile.Name(), 0755); err != nil {
		return fmt.Errorf("failed to make temp file executable: %w", err)
	}

	return u.replaceBinary(tempFile.Name(), execPath)
}

func (u *UpdateServiceImpl) extractTarGz(reader io.Reader, destDir string) error {
	gzReader, err := gzip.NewReader(reader)
	if err != nil {
		return fmt.Errorf("failed to create gzip reader: %w", err)
	}
	defer gzReader.Close()

	tarReader := tar.NewReader(gzReader)

	for {
		header, err := tarReader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("failed to read tar header: %w", err)
		}
		if err := extractTarEntry(tarReader, header, destDir); err != nil {
			return err
		}
	}

	return nil
}

func extractTarEntry(tarReader *tar.Reader, header *tar.Header, destDir string) error {
	destPath, err := secureExtractPath(destDir, header.Name)
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
		return fmt.Errorf("failed to create directory: %w", err)
	}

	switch header.Typeflag {
	case tar.TypeReg:
		return writeTarFile(tarReader, destPath, os.FileMode(header.Mode))
	case tar.TypeDir:
		if err := os.MkdirAll(destPath, os.FileMode(header.Mode)); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", destPath, err)
		}
		return nil
	case tar.TypeSymlink, tar.TypeLink:
		return fmt.Errorf("unsupported archive entry type for %s", header.Name)
	default:
		return fmt.Errorf("unsupported tar entry type %q for %s (size=%d)", header.Typeflag, header.Name, header.Size)
	}
}

func writeTarFile(src io.Reader, destPath string, mode os.FileMode) error {
	file, err := os.OpenFile(destPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("failed to create file %s: %w", destPath, err)
	}

	_, err = io.Copy(file, src)
	file.Close()
	if err != nil {
		return fmt.Errorf("failed to write file %s: %w", destPath, err)
	}
	return nil
}

func verifySHA256(data []byte, expected string) error {
	expected = strings.ToLower(strings.TrimSpace(expected))
	if expected == "" {
		return fmt.Errorf("missing expected checksum")
	}
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	if actual != expected {
		return fmt.Errorf("expected %s, got %s", expected, actual)
	}
	return nil
}

func secureExtractPath(destDir, entryName string) (string, error) {
	clean := filepath.Clean(entryName)
	if clean == "." || clean == "" {
		return "", fmt.Errorf("invalid archive entry: %q", entryName)
	}
	if filepath.IsAbs(clean) {
		return "", fmt.Errorf("archive entry uses absolute path: %q", entryName)
	}

	destPath := filepath.Join(destDir, clean)
	rel, err := filepath.Rel(destDir, destPath)
	if err != nil {
		return "", fmt.Errorf("failed to validate archive path %q: %w", entryName, err)
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("archive entry escapes destination: %q", entryName)
	}
	return destPath, nil
}

func (u *UpdateServiceImpl) fetchAssetChecksum(release *GitHubRelease, downloadURL string) (string, string, error) {
	checksumURL := findChecksumAssetURL(release)
	if checksumURL == "" {
		return "", "", fmt.Errorf("no checksum asset found in release")
	}
	assetName, err := assetNameFromURL(downloadURL)
	if err != nil {
		return "", "", err
	}

	body, err := u.downloadChecksumAsset(checksumURL)
	if err != nil {
		return checksumURL, "", err
	}
	sum := parseChecksumForAsset(string(body), assetName)
	if sum == "" {
		return checksumURL, "", fmt.Errorf("checksum for asset %q not found", assetName)
	}
	return checksumURL, sum, nil
}

func (u *UpdateServiceImpl) downloadChecksumAsset(checksumURL string) ([]byte, error) {
	req, err := http.NewRequest("GET", checksumURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create checksum request: %w", err)
	}
	req.Header.Set("User-Agent", "argonaut-update-checker")
	resp, err := u.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch checksum asset: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("checksum asset download failed with status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read checksum asset: %w", err)
	}
	return body, nil
}

func findChecksumAssetURL(release *GitHubRelease) string {
	for _, asset := range release.Assets {
		name := strings.ToLower(asset.Name)
		if strings.Contains(name, "sha256") || strings.Contains(name, "checksums") {
			return asset.BrowserDownloadURL
		}
	}
	return ""
}

func assetNameFromURL(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("failed to parse download URL: %w", err)
	}
	name := filepath.Base(u.Path)
	if name == "." || name == "/" || name == "" {
		return "", fmt.Errorf("could not infer asset name from download URL")
	}
	return name, nil
}

func parseChecksumForAsset(contents, assetName string) string {
	scanner := bufio.NewScanner(strings.NewReader(contents))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if sum := checksumFromLine(line, assetName); sum != "" {
			return sum
		}
	}
	return ""
}

func checksumFromLine(line, assetName string) string {
	parts := strings.Fields(line)
	if len(parts) >= 2 {
		candidate := strings.TrimPrefix(parts[1], "*")
		if candidate == assetName && isHexSHA256(parts[0]) {
			return strings.ToLower(parts[0])
		}
	}
	return checksumFromOpenSSLLine(line, assetName)
}

func checksumFromOpenSSLLine(line, assetName string) string {
	if !strings.HasPrefix(line, "SHA256(") {
		return ""
	}
	closeIdx := strings.Index(line, ")=")
	if closeIdx <= len("SHA256(") {
		return ""
	}
	name := strings.TrimSpace(line[len("SHA256("):closeIdx])
	hash := strings.TrimSpace(line[closeIdx+2:])
	if name == assetName && isHexSHA256(hash) {
		return strings.ToLower(hash)
	}
	return ""
}

func isHexSHA256(v string) bool {
	if len(v) != 64 {
		return false
	}
	for _, c := range v {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}

func (u *UpdateServiceImpl) findBinaryInDir(dir, binaryName string) (string, error) {
	var binaryPath string

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		if !info.IsDir() && strings.Contains(info.Name(), binaryName) {
			if info.Mode()&0111 != 0 || !strings.Contains(info.Name(), ".") {
				binaryPath = path
				return filepath.SkipDir
			}
		}

		return nil
	})

	if err != nil {
		return "", err
	}

	if binaryPath == "" {
		return "", fmt.Errorf("binary '%s' not found in directory", binaryName)
	}

	return binaryPath, nil
}

func (u *UpdateServiceImpl) replaceBinary(newBinaryPath, execPath string) error {
	logger := cblog.With("component", "update")

	if err := u.checkWritePermissions(execPath); err != nil {
		return fmt.Errorf("insufficient permissions to upgrade: %w\n\nTo fix this:\n• Run with sudo: sudo argonaut :upgrade\n• Or move argonaut to a user-writable location\n• Or upgrade manually from: https://github.com/darksworm/argonaut/releases/latest", err)
	}

	backupPath := execPath + ".backup"
	if err := u.backupBinary(execPath, backupPath); err != nil {
		return err
	}

	if err := u.installBinary(newBinaryPath, execPath, backupPath); err != nil {
		return err
	}

	os.Remove(backupPath)

	logger.Info("Binary replacement completed successfully")
	return nil
}

func (u *UpdateServiceImpl) backupBinary(execPath, backupPath string) error {
	err := u.copyFile(execPath, backupPath)
	if err == nil {
		return nil
	}
	if os.IsPermission(err) {
		return fmt.Errorf("permission denied creating backup: %w\n\nTry running with elevated permissions: sudo argonaut :upgrade", err)
	}
	return fmt.Errorf("failed to create backup: %w", err)
}

func (u *UpdateServiceImpl) installBinary(newBinaryPath, execPath, backupPath string) error {
	err := u.moveFile(newBinaryPath, execPath)
	if err == nil {
		return nil
	}

	u.moveFile(backupPath, execPath)

	if os.IsPermission(err) {
		return fmt.Errorf("permission denied replacing binary: %w\n\nTry running with elevated permissions: sudo argonaut :upgrade\nOr upgrade manually from: https://github.com/darksworm/argonaut/releases/latest", err)
	}
	return fmt.Errorf("failed to replace binary: %w", err)
}

func (u *UpdateServiceImpl) checkWritePermissions(execPath string) error {
	fileInfo, err := os.Stat(execPath)
	if err != nil {
		return fmt.Errorf("cannot access executable: %w", err)
	}

	if fileInfo.Mode().Perm()&0200 == 0 {
		return fmt.Errorf("executable is not writable")
	}

	dir := filepath.Dir(execPath)
	if err := u.testDirectoryWrite(dir); err != nil {
		return fmt.Errorf("directory '%s' is not writable: %w", dir, err)
	}

	return nil
}

func (u *UpdateServiceImpl) testDirectoryWrite(dir string) error {
	tempFile, err := os.CreateTemp(dir, "argonaut-permission-test-*")
	if err != nil {
		return err
	}
	defer os.Remove(tempFile.Name())
	tempFile.Close()
	return nil
}
