package httpapi

import "time"

func unixPointer(value *time.Time) *int64 {
	if value == nil {
		return nil
	}
	converted := value.Unix()
	return &converted
}
