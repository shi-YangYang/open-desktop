package session

import (
	"context"
	"errors"
	"sync/atomic"

	"spark-sharkode/Update"
)

// gomobile bindings for the user-facing update dialog.
func ClientVersion() string { return update.Version }
func updateOrigin(input string) string {
	if bundledRelay != "" {
		return bundledRelay
	}
	return input
}
func CheckUpdate(server string) (string, error) { return update.CheckJSON(updateOrigin(server)) }
func DownloadUpdate(server, manifest, directory string) (string, error) {
	return update.DownloadJSON(updateOrigin(server), manifest, directory)
}

// Native UI operations are scoped to the current login and relay. Leaving
// that account interrupts pending checks and downloads, not just the dialog.
func (a *Account) updateContext() (context.Context, string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.checkExpiry()
	if a.phase != "ready" {
		return nil, "", loginRequired
	}
	return a.ctx, a.server, nil
}

func (a *Account) CheckUpdate() (string, error) {
	ctx, server, err := a.updateContext()
	if err != nil {
		return "", err
	}
	return update.CheckJSONContext(ctx, server)
}

// DownloadTask keeps context and the raw transfer out of the gomobile ABI.
type DownloadTask struct {
	transfer  *update.Transfer
	withdrawn atomic.Bool
}

func (a *Account) NewDownload() (*DownloadTask, error) {
	ctx, server, err := a.updateContext()
	if err != nil {
		return nil, err
	}
	return &DownloadTask{transfer: update.NewTransfer(ctx, server)}, nil
}

func (d *DownloadTask) Start(manifest, directory string) (string, error) {
	if d == nil || d.transfer == nil {
		return "", loginRequired
	}
	path, err := d.transfer.Run(manifest, directory)
	d.withdrawn.Store(errors.Is(err, update.ErrWithdrawn))
	return path, err
}

// Withdrawn lets the UI refresh metadata without parsing localized errors.
func (d *DownloadTask) Withdrawn() bool { return d != nil && d.withdrawn.Load() }

func (d *DownloadTask) Cancel() bool {
	return d != nil && d.transfer != nil && d.transfer.Cancel()
}
func (d *DownloadTask) Received() int64 {
	if d == nil || d.transfer == nil {
		return 0
	}
	return d.transfer.Received()
}
