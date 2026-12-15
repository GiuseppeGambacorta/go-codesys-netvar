package main

import (
	"log"

	"codesys/easynetvars"
)

func main() {
	vars := []easynetvars.VarDef{
		{Name: "cmdVal", Type: easynetvars.TypeInt},
	}

	err := easynetvars.WriteGVLFile("output.gvl", vars, easynetvars.GVLOptions{
		CobID:    2,        // Diverso da 1 (che usi per input.gvl)
		Interval: "T#50ms", // Irrilevante per il receiver CODESYS, ma richiesto dallo schema XML
		MinGap:   "T#20ms",
	})
	if err != nil {
		log.Fatalf("errore creazione output.gvl: %v", err)
	}
}
