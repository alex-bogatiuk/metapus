package posting

import (
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

// CodeSequenceNotRestored: a closing of a period is posted while documents
// of its sequence before the period were changed after their own closing
// (entity.SequenceRule).
const CodeSequenceNotRestored = "SEQUENCE_NOT_RESTORED"

// NewSequenceNotRestored refuses a closing whose sequence is restored only up
// to the day boundary (in the tenant's time zone), before the period it closes.
func NewSequenceNotRestored(boundary types.Date) *apperror.AppError {
	return apperror.NewBusinessRule(CodeSequenceNotRestored, fmt.Sprintf(
		"Документы изменены задним числом с %s: сначала перепроведите закрытие периода, в который попадает эта дата",
		boundary.Format("02.01.2006"))).WithDetail("boundary", boundary.String())
}
