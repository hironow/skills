package core

// Expansion is a part of a Word that a variable or a printed text fills in.
// Start and End give its place in the word's Value.
type Expansion struct {
	Start, End int
	Name       string
	Fallback   []string
	Quoted     bool
	EachField  bool
}

// Assignment gives a variable one value, or one value after another for the
// words of a for loop.
type Assignment struct {
	Name     string
	Words    []Word
	Appends  bool
	EachWord bool
}
