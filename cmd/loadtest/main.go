package main

import (
	"bytes"
	"fmt"
	"net/http"
	"sync"
	"time"
)

const (
	DirectURL = "https://jsonplaceholder.typicode.com/posts" // Публичное API для теста
	ProxyURL  = "http://localhost:8080/v1/chat/completions"
	Requests  = 50
	APIKey    = "sk-tenant-123"
)

func main() {
	fmt.Println("Running latency overhead test...")

	// Тестируем прямой запрос
	directTime := runTest(DirectURL, "")

	// Тестируем прокси
	proxyTime := runTest(ProxyURL, APIKey)

	overhead := proxyTime - directTime
	fmt.Printf("\n--- RESULTS ---\n")
	fmt.Printf("Direct Avg Latency: %v\n", directTime)
	fmt.Printf("Proxy Avg Latency:  %v\n", proxyTime)
	fmt.Printf("Overhead: %v (%.2f%%)\n", overhead, float64(overhead)/float64(directTime)*100)
}

func runTest(url, authKey string) time.Duration {
	var total time.Duration
	var mu sync.Mutex
	var wg sync.WaitGroup

	client := &http.Client{Timeout: 5 * time.Second}
	payload := []byte(`{"title": "test payload", "body": "load testing", "userId": 1}`)

	for i := 0; i < Requests; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()

			req, _ := http.NewRequest("POST", url, bytes.NewBuffer(payload))
			req.Header.Set("Content-Type", "application/json")
			if authKey != "" {
				req.Header.Set("Authorization", "Bearer "+authKey)
			}

			start := time.Now()
			resp, err := client.Do(req)
			if err == nil {
				resp.Body.Close()
				mu.Lock()
				total += time.Since(start)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return total / time.Duration(Requests)
}