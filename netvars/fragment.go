package netvars

import (
	"errors"
	"fmt"
)

var (
	ErrEmptyVarList     = errors.New("variable definition list cannot be empty")
	ErrVariableTooLarge = errors.New("single variable exceeds maximum 256-byte datagram payload")
)

// ChunkPlan describes the variables contained in one datagram (SubIndex).
type ChunkPlan struct {
	SubIndex uint16
	StartIdx int // Inclusive index in []CodesysVar
	EndIdx   int // Exclusive index in []CodesysVar
	ByteSize int // Exact payload size in bytes (<= MaxPayloadSize)
}

// ItemCount returns the number of variables included in this chunk.
func (c ChunkPlan) ItemCount() uint16 {
	return uint16(c.EndIdx - c.StartIdx)
}

// PlanChunks splits a variable list into datagrams of at most 256 payload bytes,
// without splitting a single variable across datagrams.
func PlanChunks(defs []CodesysVar) ([]ChunkPlan, error) {
	if len(defs) == 0 {
		return nil, ErrEmptyVarList
	}

	var plans []ChunkPlan
	var subIndex uint16
	startIdx := 0
	currentBytes := 0

	for i, v := range defs {
		size, err := v.Size()
		if err != nil {
			return nil, fmt.Errorf("var %d (%s): %w", i, v.Name, err)
		}
		if size > MaxPayloadSize {
			return nil, fmt.Errorf("var %d (%s): size %d: %w", i, v.Name, size, ErrVariableTooLarge)
		}

		// Close the current chunk before adding a variable that exceeds 256 bytes.
		if currentBytes+size > MaxPayloadSize && i > startIdx {
			plans = append(plans, ChunkPlan{
				SubIndex: subIndex,
				StartIdx: startIdx,
				EndIdx:   i,
				ByteSize: currentBytes,
			})
			subIndex++
			startIdx = i
			currentBytes = 0
		}

		currentBytes += size
	}

	// Close the final chunk.
	plans = append(plans, ChunkPlan{
		SubIndex: subIndex,
		StartIdx: startIdx,
		EndIdx:   len(defs),
		ByteSize: currentBytes,
	})

	return plans, nil
}
