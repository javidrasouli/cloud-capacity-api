package idgen

import (
	"strings"

	"github.com/google/uuid"
)

func New() string {
	return "alc_" + strings.ReplaceAll(uuid.NewString(), "-", "")
}
