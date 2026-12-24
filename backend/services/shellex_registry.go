package services

import (
	"fmt"
)

func DeleteShellexHandler(root, handler string) error {
	return fmt.Errorf("%w: 外部菜单处理器只能屏蔽", ErrInvalidInput)
}
