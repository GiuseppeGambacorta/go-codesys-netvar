package main

import (
	"bufio"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"codesys/easynetvars"
)

func main() {
	// Cambia con l'IP del PLC o l'indirizzo broadcast della tua sottorete (es. "192.168.1.255")
	// Per testare in locale verso il receiver, usa "127.0.0.1" e CobID: 1
	targetIP := "127.0.0.1"
	cobID := uint16(2)

	vars := []easynetvars.VarDef{
		{Name: "cmdVal", Type: easynetvars.TypeInt},
	}

	// Opzionale: genera output.gvl pronto da importare nel progetto CODESYS
	_ = easynetvars.WriteGVLFile("output.gvl", vars, easynetvars.GVLOptions{CobID: cobID})

	client, err := easynetvars.NewClient(easynetvars.Config{
		CobID:      cobID,
		Port:       1202,
		RemoteAddr: targetIP,
		SendOnly:   true,
		Variables:  vars,
	})
	if err != nil {
		log.Fatalf("errore apertura sender UDP: %v", err)
	}
	defer client.Close()

	fmt.Printf("Pronto a inviare INT su %s:1202 (CobID=%d). Scrivi un numero e premi Invio (q per uscire):\n",
		targetIP, cobID)

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("> ")
		if !scanner.Scan() {
			break
		}

		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		if strings.EqualFold(text, "q") {
			break
		}

		n, err := strconv.ParseInt(text, 10, 16)
		if err != nil {
			fmt.Printf("Valore non valido (inserisci un INT tra -32768 e 32767): %v\n", err)
			continue
		}

		if err := client.SendValues([]any{int16(n)}); err != nil {
			log.Printf("errore invio: %v", err)
			continue
		}

		fmt.Printf("Inviato cmdVal = %d\n", int16(n))
	}
}
