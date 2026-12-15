package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"time"

	"codesys/netvars"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	remoteIP := flag.String("remote", "127.0.0.1", "UDP destination IP address")
	httpAddress := flag.String("http", "127.0.0.1:8080", "HTTP API listen address")
	flag.Parse()

	inputSpec, err := readProjectGVL("input.gvl")
	if err != nil {
		return fmt.Errorf("cannot read input.gvl: %w", err)
	}
	outputSpec, err := readProjectGVL("output.gvl")
	if err != nil {
		return fmt.Errorf("cannot read output.gvl: %w (generate it with go run ./GVL)", err)
	}

	receiver, err := netvars.NewClient(netvars.Config{
		CobID:       outputSpec.CobID,
		Port:        outputSpec.Port,
		ReadTimeout: 5 * time.Second,
		Variables:   outputSpec.Variables,
	})
	if err != nil {
		return fmt.Errorf("cannot open UDP receiver: %w", err)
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
		return fmt.Errorf("cannot open UDP sender: %w", err)
	}
	defer sender.Close()

	service, err := newAPIService(inputSpec, outputSpec, sender)
	if err != nil {
		return err
	}

	server := &http.Server{
		Addr:              *httpAddress,
		Handler:           service.handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	log.Printf("Sending controller inputs to %s:%d (CobID=%d)", *remoteIP, inputSpec.Port, inputSpec.CobID)
	log.Printf("Receiving controller outputs on UDP :%d (CobID=%d)", outputSpec.Port, outputSpec.CobID)

	go receiveLoop(ctx, receiver, service, outputSpec.Variables)
	serverErrors := make(chan error, 1)
	go func() {
		log.Printf("HTTP API listening on http://%s", *httpAddress)
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-serverErrors:
		return fmt.Errorf("HTTP server failed: %w", err)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down HTTP server: %w", err)
	}
	return nil
}

func readProjectGVL(name string) (netvars.GVLSpec, error) {
	paths := []string{name, filepath.Join("..", name)}
	var missingErr error
	for _, path := range paths {
		spec, err := netvars.ReadGVLFile(path)
		if err == nil {
			return spec, nil
		}
		if !os.IsNotExist(err) {
			return netvars.GVLSpec{}, fmt.Errorf("%s: %w", path, err)
		}
		missingErr = err
	}
	return netvars.GVLSpec{}, fmt.Errorf("file not found in current or parent directory: %w", missingErr)
}

func receiveLoop(ctx context.Context, receiver *netvars.Client, service *apiService, vars []netvars.CodesysVar) {
	for ctx.Err() == nil {
		values, err := receiver.ReadValues(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			if errors.Is(err, netvars.ErrReadTimeout) {
				continue
			}
			log.Printf("UDP receive error: %v", err)
			continue
		}
		service.setOutput(vars, values)
	}
}
