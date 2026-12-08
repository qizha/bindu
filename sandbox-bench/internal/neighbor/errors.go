package neighbor

import "errors"

var (
	ErrInvalidConfig = errors.New("invalid neighbor configuration")
	ErrUnsupported   = errors.New("neighbor capability unsupported")
)
