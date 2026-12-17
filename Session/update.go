package session

import "spark-sharkode/Update"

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
