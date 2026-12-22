package printing

// LabelFormat is the size of one label in millimetres and how labels lie on
// paper: a sheet format fills A4 pages to be cut, any other prints one label
// per page of its own size, as label printers do.
type LabelFormat struct {
	Width, Height int
	Sheet         bool
}

var (
	// LabelRoll is the common 58 × 40 mm label of a thermal printer.
	LabelRoll = LabelFormat{Width: 58, Height: 40}
	// LabelSheet lays 21 price tags on an A4 page.
	LabelSheet = LabelFormat{Width: 63, Height: 39, Sheet: true}
)

// MaxLabels bounds the labels of one page set, copies included.
const MaxLabels = 1000

// Labels is a set of labels of one format. The values are formatted already
// and hold only what the reader may see.
type Labels struct {
	Title  string
	Format LabelFormat
	Items  []Label
}

// Label is one label and how many copies of it to print. An empty value takes
// no space.
type Label struct {
	Title  string
	Lines  []string
	Price  string
	Footer string
	Copies int
}
