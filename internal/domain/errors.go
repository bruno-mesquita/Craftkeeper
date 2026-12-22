// Package domain holds entities, value rules and errors. It imports nothing from infrastructure.
package domain

import "errors"

var (
	ErrNotFound             = errors.New("not found")
	ErrInvalidInput         = errors.New("invalid input")
	ErrInvalidCredentials   = errors.New("invalid credentials")
	ErrUnauthenticated      = errors.New("unauthenticated")
	ErrRateLimited          = errors.New("rate limited")
	ErrSetupCompleted       = errors.New("setup already completed")
	ErrSetupTokenInvalid    = errors.New("invalid setup token")
	ErrDockerUnavailable    = errors.New("docker unavailable")
	ErrDockerFailed         = errors.New("docker rejected the operation")
	ErrServerRunning        = errors.New("server is running")
	ErrServerNotRunning     = errors.New("server is not running")
	ErrSoftwareIncompatible = errors.New("the other software keeps its files and world differently")
	ErrAutoPauseUnsupported = errors.New("this software cannot pause while empty")
	ErrContainerMissing     = errors.New("server container is missing")
	ErrPortInUse            = errors.New("port already in use")
	ErrNotManaged           = errors.New("container is not managed by this server")

	ErrInstallerUnavailable = errors.New("version source unavailable")

	ErrPlayerNotFound           = errors.New("no Minecraft account has this name")
	ErrAccountLookupUnavailable = errors.New("Mojang account lookup unavailable")
	ErrGameUnreachable          = errors.New("the game is not answering on its port")

	ErrFileExists          = errors.New("file already exists")
	ErrNotDirectory        = errors.New("not a directory")
	ErrIsDirectory         = errors.New("is a directory")
	ErrFileChanged         = errors.New("file changed since it was read")
	ErrFileTooLarge        = errors.New("file too large")
	ErrNotText             = errors.New("not a text file")
	ErrInvalidArchive      = errors.New("invalid archive")
	ErrArchiveTooLarge     = errors.New("archive too large")
	ErrInsufficientStorage = errors.New("insufficient storage")

	ErrBackupInProgress = errors.New("a backup or restore of this server is in progress")
	ErrBackupNotReady   = errors.New("backup is not ready")
	ErrServerBusy       = errors.New("server is starting or restarting")
	ErrBackupFailed     = errors.New("the automatic backup failed")

	ErrInvalidWorld  = errors.New("the archive does not contain a Minecraft world")
	ErrModpackServer = errors.New("the server runs a modpack, which sets its own version")

	ErrModsUnsupported     = errors.New("the server has no mod loader")
	ErrModIncompatible     = errors.New("the mod is incompatible with an installed mod")
	ErrModrinthUnavailable = errors.New("Modrinth unavailable")

	ErrModpackUnsupported      = errors.New("the modpack version uses a loader or game version the panel cannot run")
	ErrCurseForgeNotConfigured = errors.New("no CurseForge API key is configured")
	ErrCurseForgeKeyInvalid    = errors.New("CurseForge refused the API key")
	ErrCurseForgeUnavailable   = errors.New("CurseForge unavailable")
)

// ValidationError describes which input field is invalid. It wraps ErrInvalidInput.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string { return e.Field + ": " + e.Message }
func (e *ValidationError) Unwrap() error { return ErrInvalidInput }
