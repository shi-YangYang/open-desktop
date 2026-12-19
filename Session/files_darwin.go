package session

import "golang.org/x/sys/unix"

// VerifiedFile gives the Apple exporter its own descriptor for a read-only
// mapping. The caller closes it even if the transport is closed concurrently.
func (f *FileTransfer) VerifiedFile(id string, size int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state.State != "verified" || f.state.ID != id || f.state.Size != size {
		return -1, noTransfer
	}
	return unix.FcntlInt(f.stage.Fd(), unix.F_DUPFD_CLOEXEC, 0)
}
