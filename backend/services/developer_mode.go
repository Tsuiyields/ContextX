package services

import (
	"errors"
	"fmt"

	"golang.org/x/sys/windows/registry"
)

// DeveloperModeEnabled reads the local Windows Developer Mode setting.
// It does not change it or predict whether policy will permit registration.
func DeveloperModeEnabled() (bool, error) {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE,
		`SOFTWARE\Microsoft\Windows\CurrentVersion\AppModelUnlock`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("读取开发人员模式设置: %w", err)
	}
	defer key.Close()

	value, kind, err := key.GetIntegerValue("AllowDevelopmentWithoutDevLicense")
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("读取开发人员模式状态: %w", err)
	}
	if kind != registry.DWORD || value > 1 {
		return false, fmt.Errorf("开发人员模式设置值无效")
	}
	return value == 1, nil
}
