package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"

	"codesys/easynetvars"
)

func main() {
	spec, err := easynetvars.ReadGVLFile("input.gvl")
	if err != nil {
		log.Fatalf("errore parsing input.gvl: %v", err)
	}

	client, err := easynetvars.NewClient(easynetvars.Config{
		CobID:     spec.CobID,
		Port:      1203,
		Variables: spec.Variables,
	})
	if err != nil {
		log.Fatalf("errore apertura receiver UDP: %v", err)
	}
	defer client.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	fmt.Printf("In ascolto su UDP :1202 (CobID=%d, variabili=%d)... Premi Ctrl+C per uscire.\n",
		spec.CobID, len(spec.Variables))

	for {
		vals, err := client.ReadValues(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				fmt.Println("\nChiusura receiver.")
				return
			}
			// Se scade il ReadTimeout (5s) perché il PLC è fermo, continua ad attendere
			if errors.Is(err, easynetvars.ErrReadTimeout) {
				continue
			}
			log.Printf("errore lettura: %v", err)
			continue
		}

		for i, v := range spec.Variables {
			fmt.Printf("%s = %v  ", v.Name, vals[i])
		}
		fmt.Println()
	}
}
