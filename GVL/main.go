package main

import (
	"log"

	"codesys/netvars"
)

func main() {
	vars := []netvars.CodesysVar{
		{Name: "cmdVal", Type: netvars.TypeInt},
	}

	err := netvars.WriteGVLFile("output.gvl", vars, netvars.GVLOptions{
		CobID:    2,
		Port:     1202,
		Interval: "T#50ms",
		MinGap:   "T#20ms",
	})
	if err != nil {
		log.Fatalf("cannot create output.gvl: %v", err)
	}
}
