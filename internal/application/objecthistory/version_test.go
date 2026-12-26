package objecthistory_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/application/objecthistory"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/eventlog"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

type sheet struct {
	entity.Document
	Rows []sheetRow `db:"-" json:"rows" meta:"label:Строки"`
}

type sheetRow struct {
	LineID id.ID  `db:"line_id" json:"lineId" meta:"type:id"`
	LineNo int    `db:"line_no" json:"lineNo" meta:"label:№"`
	Name   string `db:"name" json:"name" meta:"label:Имя"`
	Count  int    `db:"count" json:"count" meta:"label:Количество"`
	Note   string `db:"note" json:"note" meta:"label:Примечание"`
}

// journal keeps the records of one object, oldest first.
type journal struct{ records []eventlog.HistoryRecord }

func (j *journal) ObjectHistory(_ context.Context, query eventlog.HistoryQuery) (eventlog.HistoryPage, error) {
	from := 0
	if query.Cursor != "" {
		from, _ = strconv.Atoi(query.Cursor)
	}
	newest := slices.Clone(j.records)
	slices.Reverse(newest)
	page := eventlog.HistoryPage{Records: newest[from:min(from+3, len(newest))]}
	if from+3 < len(newest) {
		page.NextCursor = strconv.Itoa(from + 3)
	}
	return page, nil
}

// sheetHistory writes versions of a sheet the way a service does.
type sheetHistory struct {
	t       *testing.T
	def     metadata.EntityDef
	journal journal
	saved   []sheet
}

func newSheetHistory(t *testing.T) *sheetHistory {
	def := metadata.Inspect(sheet{}, "sheet", metadata.TypeDocument)
	def.TableParts[0].SQLTable = "doc_sheets__rows"
	return &sheetHistory{t: t, def: def}
}

func (h *sheetHistory) save(rows ...sheetRow) id.ID {
	h.t.Helper()
	next := sheet{Rows: slices.Clone(rows)}
	for i := range next.Rows {
		next.Rows[i].LineNo = i + 1
	}
	record := eventlog.HistoryRecord{ID: id.New(), Type: eventlog.EventDocumentCreate}
	if len(h.saved) > 0 {
		changes, err := objecthistory.NewDiffer(h.def).Diff(&h.saved[len(h.saved)-1], &next)
		require.NoError(h.t, err)
		stored, err := json.Marshal(changes)
		require.NoError(h.t, err)
		require.NoError(h.t, json.Unmarshal(stored, &record.Changes))
		record.Type = eventlog.EventDocumentUpdate
	}
	h.journal.records = append(h.journal.records, record)
	h.saved = append(h.saved, next)
	return record.ID
}

func (h *sheetHistory) read(record id.ID) (objecthistory.Version, error) {
	reader := objecthistory.NewReader(&h.journal, h.def, func(string) string { return "" })
	return reader.ReadVersion(h.t.Context(), &h.saved[len(h.saved)-1], id.New(), record)
}

func (h *sheetHistory) part(record id.ID) objecthistory.VersionPart {
	h.t.Helper()
	version, err := h.read(record)
	require.NoError(h.t, err)
	require.Len(h.t, version.Parts, 1)
	return version.Parts[0]
}

// shown writes the lines of a part: what they are, their number and values.
func shown(part objecthistory.VersionPart) []string {
	rows := []string{}
	for _, line := range part.Lines {
		row := fmt.Sprintf("%s %d", line.Kind, line.No)
		for i, cell := range line.Cells {
			row += " " + part.Columns[i].Label + "="
			if cell.Was != nil {
				row += cell.Was.Text + "→"
			}
			if cell.Value == nil {
				row += "?"
			} else {
				row += cell.Value.Text
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func TestVersionShowsLinesWhereTheyWere(t *testing.T) {
	h := newSheetHistory(t)
	a, b, c, d := sheetRow{LineID: id.New(), Name: "a", Count: 1}, sheetRow{LineID: id.New(), Name: "b", Count: 2}, sheetRow{LineID: id.New(), Name: "c"}, sheetRow{LineID: id.New(), Name: "d", Count: 4}
	created := h.save(a, b, c)
	more := a
	more.Count = 3
	edited := h.save(more, d, c)
	untouched := h.save(more, d, c)
	h.save(d)

	require.Equal(t, []string{"same 1 Имя=a Количество=1", "same 2 Имя=b Количество=2", "same 3 Имя=c Количество=0"}, shown(h.part(created)))
	part := h.part(edited)
	require.True(t, part.Complete)
	require.Equal(t, []string{
		"changed 1 Имя=a Количество=1→3", "removed 2 Имя=b Количество=2", "added 2 Имя=d Количество=4", "same 3 Имя=c Количество=0",
	}, shown(part))
	require.Equal(t, []string{"same 1 Имя=a Количество=3", "same 2 Имя=d Количество=4", "same 3 Имя=c Количество=0"}, shown(h.part(untouched)))
	require.Equal(t, []string{"removed 1 Имя=a Количество=3", "same 1 Имя=d Количество=4", "removed 3 Имя=c Количество=0"},
		shown(h.part(h.journal.records[3].ID)))

	_, err := h.read(id.New())
	require.True(t, apperror.IsNotFound(err))
}

// Whatever was done to the lines, taking the records back gives each version
// as it was stored.
func TestVersionsAreTheStoredOnes(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for range 50 {
		h := newSheetHistory(t)
		var rows []sheetRow
		var records []id.ID
		for range 12 {
			for range 1 + random.IntN(4) {
				at := random.IntN(len(rows) + 1)
				switch action := random.IntN(3); {
				case action == 0 || at == len(rows):
					rows = slices.Insert(rows, at, sheetRow{LineID: id.New(), Name: fmt.Sprint("n", random.IntN(9)), Count: random.IntN(3)})
				case action == 1:
					rows = slices.Delete(rows, at, at+1)
				default:
					rows[at].Count, rows[at].Note = random.IntN(3), []string{"", "x"}[random.IntN(2)]
				}
			}
			records = append(records, h.save(rows...))
		}
		for i, record := range records {
			version, err := h.read(record)
			require.NoError(t, err)
			var lines []string
			for _, part := range version.Parts {
				require.True(t, part.Complete)
				for _, line := range part.Lines {
					if line.Kind == objecthistory.LineRemoved {
						continue
					}
					values := map[string]string{}
					for at, cell := range line.Cells {
						if cell.Value.Kind != objecthistory.KindEmpty {
							values[part.Columns[at].Label] = cell.Value.Text
						}
					}
					count := values["Количество"]
					if count == "" {
						count = "0" // no line of the version has one
					}
					lines = append(lines, fmt.Sprint(line.No, values["Имя"], " ", count, values["Примечание"]))
				}
			}
			var want []string
			for _, row := range h.saved[i].Rows {
				want = append(want, fmt.Sprint(row.LineNo, row.Name, " ", row.Count, row.Note))
			}
			require.Equal(t, want, lines)
		}
	}
}

// A record that left lines out or does not fit the object hides the lines of
// the versions before it, not what they changed.
func TestVersionWithoutItsLines(t *testing.T) {
	h := newSheetHistory(t)
	a, b := sheetRow{LineID: id.New(), Name: "a", Count: 1, Note: "x"}, sheetRow{LineID: id.New(), Name: "b", Count: 2}
	h.save(a, b)
	more := a
	more.Count = 3
	edited := h.save(more)
	loaded := []sheetRow{more}
	for i := range objecthistory.MaxLines + 20 {
		loaded = append(loaded, sheetRow{LineID: id.New(), Name: strconv.Itoa(i)})
	}
	full := h.save(loaded...)

	part := h.part(full)
	require.True(t, part.Complete)
	require.Equal(t, 20, part.Omitted)
	require.Len(t, part.Lines, objecthistory.MaxLines+21)

	part = h.part(edited)
	require.False(t, part.Complete)
	require.Equal(t, []string{"changed 1 Имя=? Количество=1→3", "removed 2 Имя=b Количество=2"}, shown(part))

	part = h.part(h.journal.records[0].ID)
	require.False(t, part.Complete)
	require.Empty(t, part.Lines)

	// The lines were written past the journal.
	h = newSheetHistory(t)
	h.save(a)
	edited = h.save(more)
	h.saved[1].Rows[0].Count = 7
	require.False(t, h.part(edited).Complete)
}
