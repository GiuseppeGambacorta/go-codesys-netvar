package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"codesys/netvars"
)

func main() {
	remoteIP := flag.String("remote", "127.0.0.1", "UDP destination IP address")
	flag.Parse()

	inputSpec, err := netvars.ReadGVLFile("input.gvl")
	if err != nil {
		log.Fatalf("cannot read input.gvl: %v", err)
	}

	outputSpec, err := netvars.ReadGVLFile("output.gvl")
	if err != nil {
		log.Fatalf("cannot read output.gvl: %v", err)
	}

	receiver, err := netvars.NewClient(netvars.Config{
		CobID:       outputSpec.CobID,
		Port:        outputSpec.Port,
		ReadTimeout: 5 * time.Second,
		Variables:   outputSpec.Variables,
	})
	if err != nil {
		log.Fatalf("cannot open UDP receiver: %v", err)
	}
	defer receiver.Close()

	sender, err := netvars.NewClient(netvars.Config{
		CobID:      inputSpec.CobID,
		Port:       inputSpec.Port,
		RemoteAddr: *remoteIP,
		SendOnly:   true,
		Variables:  inputSpec.Variables,
	})
	if err != nil {
		log.Fatalf("cannot open UDP sender: %v", err)
	}
	defer sender.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	fmt.Printf("Receiving controller outputs from UDP :%d (CobID=%d)\n", outputSpec.Port, outputSpec.CobID)
	fmt.Printf("Sending controller inputs to %s:%d (CobID=%d)\n", *remoteIP, inputSpec.Port, inputSpec.CobID)
	fmt.Println("Enter values separated by spaces, or q to exit.")

	go readLoop(ctx, receiver, outputSpec.Variables)
	cliLoop(ctx, sender, inputSpec.Variables, stop)
}

func readLoop(ctx context.Context, client *netvars.Client, vars []netvars.CodesysVar) {
	for ctx.Err() == nil {
		vals, err := client.ReadValues(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, netvars.ErrReadTimeout) {
				continue
			}
			log.Printf("read error: %v", err)
			continue
		}

		for i, v := range vars {
			fmt.Printf("%s = %v  ", v.Name, vals[i])
		}
		fmt.Println()
	}
}

func cliLoop(ctx context.Context, sender *netvars.Client, vars []netvars.CodesysVar, stop context.CancelFunc) {
	scanner := bufio.NewScanner(os.Stdin)
	for ctx.Err() == nil {
		fmt.Print("> ")
		if !scanner.Scan() {
			stop()
			return
		}

		text := strings.TrimSpace(scanner.Text())
		if text == "" {
			continue
		}
		if strings.EqualFold(text, "q") {
			stop()
			return
		}

		fields := strings.Fields(text)
		if len(fields) != len(vars) {
			fmt.Printf("Expected values: %d", len(vars))
			for _, v := range vars {
				fmt.Printf(" %s", v.Name)
			}
			fmt.Println()
			continue
		}

		values := make([]any, len(vars))
		valid := true
		for i, v := range vars {
			switch v.Type {
			case netvars.TypeInt:
				n, err := strconv.ParseInt(fields[i], 10, 16)
				if err != nil {
					valid = false
				} else {
					values[i] = int16(n)
				}
			default:
				fmt.Printf("CLI does not support type %s\n", v.Type)
				valid = false
			}
		}
		if !valid {
			fmt.Println("Invalid value")
			continue
		}

		if err := sender.SendValues(values); err != nil {
			log.Printf("send error: %v", err)
			continue
		}
		fmt.Print("Sent")
		for i, v := range vars {
			fmt.Printf(" %s=%v", v.Name, values[i])
		}
		fmt.Println()
	}
}
