package dto

import "github.com/alex-bogatiuk/metapus/internal/application/objecthistory"

// ObjectHistoryResponse is GET /catalog/<route>/:id/history and
// GET /document/<route>/:id/history. The next page is the same request with
// cursor=<nextCursor>.
type (
	ObjectHistoryResponse = objecthistory.Page
	ObjectHistoryRecord   = objecthistory.Record
	ObjectHistoryChange   = objecthistory.Change
	ObjectHistoryValue    = objecthistory.Value
	ObjectHistoryPart     = objecthistory.Part
	ObjectHistoryLine     = objecthistory.Line
)

// ObjectVersionResponse is GET /catalog/<route>/:id/history/<recordId> and
// GET /document/<route>/:id/history/<recordId>: the lines of the object as the
// write of the record left them.
type (
	ObjectVersionResponse = objecthistory.Version
	ObjectVersionPart     = objecthistory.VersionPart
	ObjectVersionColumn   = objecthistory.VersionColumn
	ObjectVersionLine     = objecthistory.VersionLine
	ObjectVersionCell     = objecthistory.VersionCell
)
