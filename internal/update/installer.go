// Package update defines the installation boundary used by the shared browser.
// Output backends never download releases or replace application files.
package update

import (
	"context"
	"errors"
	"fmt"

	"mistervision/internal/release"
)

// ErrManual means the release cannot be installed by this updater protocol.
var ErrManual = errors.New("this release requires manual installation")

// ErrRecovery requires the caller to exit before using a possibly mixed installation.
// Startup can retry rollback after the underlying storage problem is resolved.
var ErrRecovery = errors.New("installation recovery required")

// ErrManualRecovery means the rollback files cannot be verified. Preserve them
// and reinstall the complete release before starting the application again.
var ErrManualRecovery = fmt.Errorf("%w: cannot verify rollback files. Manual reinstall required", ErrRecovery)

// Phase identifies work that can be shown without exposing paths or network errors.
type Phase uint8

const (
	// Downloading transfers the checksums and archive to temporary storage.
	Downloading Phase = iota
	// Validating verifies archive contents and prepares rollback copies.
	Validating
	// Installing replaces the validated files. Cancellation still rolls back.
	Installing
)

// Progress is a copied installation snapshot. Total is zero when size is unknown.
// Received and Total count downloaded archive bytes, not extracted bytes.
type Progress struct {
	Phase           Phase
	Received, Total int64
}

// Installer applies a release on a supported installation target. Install must
// honor cancellation and finish rollback before returning a cancellation error.
// notify is optional and called serially on the worker. It must return promptly.
// After success, the caller must exit before starting another media player.
// A supported launcher can then start the updated application.
type Installer interface {
	Install(context.Context, release.Status, func(Progress)) error
}

// ErrDownload identifies an update transfer failure. Wrapped filesystem errors
// can still identify storage failures while downloading.
var ErrDownload = errors.New("update download failed")

// ErrVerification means the downloaded release failed integrity or format checks.
var ErrVerification = errors.New("update verification failed")
