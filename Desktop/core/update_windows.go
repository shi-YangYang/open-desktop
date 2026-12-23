package desktop

import "spark-sharkode/Update"

func installClient(exe, path string, _ update.Manifest) error {
	return replacePortable(exe, path)
}
