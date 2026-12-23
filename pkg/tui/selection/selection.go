package selection

type Position struct {
	Row int
	Col int
}

type Selection struct {
	Start      Position
	End        Position
	Active     bool
	HasContent bool
}

func New() *Selection {
	return &Selection{}
}

func (s *Selection) Clear() {
	s.Start = Position{}
	s.End = Position{}
	s.Active = false
	s.HasContent = false
}

func (s *Selection) SetStart(pos Position) {
	s.Start = pos
	s.End = pos
	s.Active = true
	s.HasContent = false
}

func (s *Selection) SetEnd(pos Position) {
	s.End = pos
}

func (s *Selection) Finalize() bool {
	s.Active = false
	s.HasContent = s.Start != s.End
	return s.HasContent
}

func (s *Selection) Normalize() (start, end Position) {
	start, end = s.Start, s.End

	if end.Row < start.Row || (end.Row == start.Row && end.Col < start.Col) {
		start, end = end, start
	}

	return start, end
}

func (s *Selection) GetBounds() (startRow, startCol, endRow, endCol int) {
	start, end := s.Normalize()
	return start.Row, start.Col, end.Row, end.Col
}

func (s *Selection) Contains(row, col int) bool {
	if !s.HasContent && !s.Active {
		return false
	}

	startRow, startCol, endRow, endCol := s.GetBounds()

	if row < startRow || (row == startRow && col < startCol) {
		return false
	}

	if row > endRow || (row == endRow && col > endCol) {
		return false
	}

	return true
}

func (s *Selection) IsEmpty() bool {
	return !s.HasContent && !s.Active
}

func (s *Selection) ExtractText(lines []string) string {
	if s.IsEmpty() {
		return ""
	}

	startRow, startCol, endRow, endCol := s.GetBounds()

	if startRow >= len(lines) {
		return ""
	}
	if endRow >= len(lines) {
		endRow = len(lines) - 1
	}

	bounds := textBounds{startRow: startRow, startCol: startCol, endRow: endRow, endCol: endCol}
	var result []byte
	for row := startRow; row <= endRow; row++ {
		if row >= len(lines) {
			break
		}
		result = append(result, bounds.rowText(row, lines[row])...)

		if row < endRow {
			result = append(result, '\n')
		}
	}

	return string(result)
}

type textBounds struct {
	startRow, startCol, endRow, endCol int
}

func (b textBounds) rowText(row int, line string) string {
	lineRunes := []rune(line)
	colStart, colEnd := b.rowColumns(row, len(lineRunes))
	if colStart < colEnd {
		return string(lineRunes[colStart:colEnd])
	}
	return ""
}

func (b textBounds) rowColumns(row, lineLen int) (colStart, colEnd int) {
	if row == b.startRow {
		colStart = b.startCol
	} else {
		colStart = 0
	}

	if row == b.endRow {
		colEnd = b.endCol
	} else {
		colEnd = lineLen
	}

	if colStart > lineLen {
		colStart = lineLen
	}
	if colEnd > lineLen {
		colEnd = lineLen
	}
	return colStart, colEnd
}
