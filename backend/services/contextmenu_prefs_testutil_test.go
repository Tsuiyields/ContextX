package services

import (
	"golang.org/x/sys/windows/registry"
)

// registryDeletePreference removes a test-created preference subkey.
func registryDeletePreference(family string) {
	registry.DeleteKey(registry.CURRENT_USER,
		contextMenuPrefsPath+`\extensions\`+family)
}
