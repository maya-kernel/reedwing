// Package qr draws short texts as QR codes. It knows only one size, version 5 with error
// correction L, which is all that setting up an authenticator app needs.
package qr

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// Size is the number of modules along each side, without the quiet zone around the code.
	Size = 37

	dataBytes       = 108
	correctionBytes = 26
	// The kind of content and the length of the text take 12 bits.
	maxTextBytes = dataBytes - 2

	finderSize      = 7
	timingLine      = 6
	alignmentCentre = 30

	// formatBits say correction L with mask 0, and already hold their own error correction.
	formatBits = 0b111011111000100
)

// ErrTooLong means a text doesn't fit.
var ErrTooLong = errors.New("the text is too long for this QR code")

// Path returns the dark modules as the path of an SVG picture, one unit per module.
func Path(text string) (string, error) {
	if len(text) > maxTextBytes {
		return "", ErrTooLong
	}
	data := encode(text)
	code := &drawing{}
	code.drawPatterns()
	code.drawFormat()
	code.drawData(append(data, correction(data)...))
	return code.path(), nil
}

// encode packs the text as bytes: four bits for the kind, eight for the length, the text, and
// four that end it. So every byte is shifted by half.
func encode(text string) []byte {
	const byteMode = 0b0100
	data := make([]byte, 0, dataBytes)
	pending := byte(byteMode)
	for _, next := range append([]byte{byte(len(text))}, text...) {
		data = append(data, pending<<4|next>>4)
		pending = next & 0x0f
	}
	data = append(data, pending<<4)

	for padding := byte(0xec); len(data) < dataBytes; padding ^= 0xec ^ 0x11 {
		data = append(data, padding)
	}
	return data
}

// correction returns the Reed-Solomon bytes: what is left after dividing by the generator.
func correction(data []byte) []byte {
	generator := generator()
	rest := make([]byte, correctionBytes)
	for _, value := range data {
		factor := value ^ rest[0]
		copy(rest, rest[1:])
		rest[correctionBytes-1] = 0
		for position, coefficient := range generator {
			rest[position] ^= multiply(coefficient, factor)
		}
	}
	return rest
}

// generator multiplies (x - 2^0) to (x - 2^25). Its first coefficient, always 1, is left out.
func generator() []byte {
	coefficients := make([]byte, correctionBytes)
	coefficients[correctionBytes-1] = 1
	root := byte(1)
	for range correctionBytes {
		for position := range coefficients {
			coefficients[position] = multiply(coefficients[position], root)
			if position+1 < correctionBytes {
				coefficients[position] ^= coefficients[position+1]
			}
		}
		root = multiply(root, 2)
	}
	return coefficients
}

// multiply works in the field of 256 elements that QR codes use.
func multiply(one, other byte) byte {
	const fieldPolynomial = 0x11d
	product := 0
	for bit := 7; bit >= 0; bit-- {
		product <<= 1
		if product > 0xff {
			product ^= fieldPolynomial
		}
		if other>>bit&1 == 1 {
			product ^= int(one)
		}
	}
	return byte(product)
}

// drawing holds modules by row and column.
type drawing struct {
	isDark [Size][Size]bool
	// isFixed marks what belongs to the patterns, so data goes around it.
	isFixed [Size][Size]bool
}

func (code *drawing) fix(row, column int, isDark bool) {
	if row < 0 || row >= Size || column < 0 || column >= Size {
		return
	}
	code.isDark[row][column] = isDark
	code.isFixed[row][column] = true
}

func (code *drawing) drawPatterns() {
	for position := range Size {
		code.fix(timingLine, position, position%2 == 0)
		code.fix(position, timingLine, position%2 == 0)
	}

	const finderCentre = finderSize / 2
	code.drawSquares(finderCentre, finderCentre, finderCentre+1)
	code.drawSquares(finderCentre, Size-1-finderCentre, finderCentre+1)
	code.drawSquares(Size-1-finderCentre, finderCentre, finderCentre+1)
	code.drawSquares(alignmentCentre, alignmentCentre, 2)
}

// drawSquares draws squares inside each other. A finder is the larger kind: its centre is
// thicker, and a light border keeps it apart.
func (code *drawing) drawSquares(centreRow, centreColumn, reach int) {
	const lightInFinder, border = 2, 4
	for row := -reach; row <= reach; row++ {
		for column := -reach; column <= reach; column++ {
			distance := max(abs(row), abs(column))
			isLight := distance == lightInFinder || distance == border
			if reach < border {
				isLight = distance == 1
			}
			code.fix(centreRow+row, centreColumn+column, !isLight)
		}
	}
}

// drawFormat writes the format twice, so one damaged corner doesn't matter.
func (code *drawing) drawFormat() {
	const line = finderSize + 1
	for bit := range 15 {
		isDark := formatBits>>bit&1 == 1

		switch {
		case bit < timingLine:
			code.fix(bit, line, isDark)
		case bit < line:
			code.fix(bit+1, line, isDark)
		case bit == line:
			code.fix(line, finderSize, isDark)
		default:
			code.fix(line, 14-bit, isDark)
		}

		if bit < line {
			code.fix(line, Size-1-bit, isDark)
		} else {
			code.fix(Size-15+bit, line, isDark)
		}
	}
	// This one is always dark.
	code.fix(Size-line, line, true)
}

// drawData fills two columns at a time from the right, up and down in turn.
func (code *drawing) drawData(data []byte) {
	next := 0
	isUpwards := true
	for right := Size - 1; right > 0; right -= 2 {
		if right == timingLine {
			right--
		}
		for step := range Size {
			row := step
			if isUpwards {
				row = Size - 1 - step
			}
			for _, column := range []int{right, right - 1} {
				if code.isFixed[row][column] {
					continue
				}
				isDark := next < 8*len(data) && data[next/8]>>(7-next%8)&1 == 1
				isMasked := (row+column)%2 == 0
				code.isDark[row][column] = isDark != isMasked
				next++
			}
		}
		isUpwards = !isUpwards
	}
}

func (code *drawing) path() string {
	var path strings.Builder
	for row := range Size {
		for column := 0; column < Size; column++ {
			start := column
			for column < Size && code.isDark[row][column] {
				column++
			}
			if length := column - start; length > 0 {
				fmt.Fprintf(&path, "M%d %dh%dv1h-%dz", start, row, length, length)
			}
		}
	}
	return path.String()
}

func abs(number int) int {
	return max(number, -number)
}
