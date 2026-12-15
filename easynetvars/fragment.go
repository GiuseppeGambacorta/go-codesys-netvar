package easynetvars

import (
	"errors"
	"fmt"
)

var (
	ErrEmptyVarList     = errors.New("variable definition list cannot be empty")
	ErrVariableTooLarge = errors.New("single variable exceeds maximum 256-byte datagram payload")
)

// ChunkPlan descrive quale sottoinsieme di variabili entra in un singolo datagramma (SubIndex).
type ChunkPlan struct {
	SubIndex uint16
	StartIdx int // Inclusivo, indice in []VarDef
	EndIdx   int // Esclusivo, indice in []VarDef (usabile direttamente come defs[StartIdx:EndIdx])
	ByteSize int // Dimensione esatta del payload in byte (<= MaxPayloadSize)
}

// ItemCount restituisce il numero di variabili incluse in questo chunk.
func (c ChunkPlan) ItemCount() uint16 {
	return uint16(c.EndIdx - c.StartIdx)
}

// PlanChunks suddivide una lista di VarDef in datagrammi da massimo 256 byte di payload,
// senza spezzare mai una singola variabile a metà tra due pacchetti.
func PlanChunks(defs []VarDef) ([]ChunkPlan, error) {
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

		// Se aggiungere questa variabile supera i 256 byte, chiudiamo il chunk precedente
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

	// Chiude l'ultimo chunk rimanente
	plans = append(plans, ChunkPlan{
		SubIndex: subIndex,
		StartIdx: startIdx,
		EndIdx:   len(defs),
		ByteSize: currentBytes,
	})

	return plans, nil
}
