package session

import "spark-sharkode/Update"

// gomobile bindings for the user-facing update dialog.
func ClientVersion() string                     { return update.Version }
func CheckUpdate(server string) (string, error) { return update.CheckJSON(server) }
func DownloadUpdate(server, manifest, directory string) (string, error) {
	return update.DownloadJSON(server, manifest, directory)
}
