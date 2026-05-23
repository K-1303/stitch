package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"text/tabwriter"
)

func runCLI() {
	if len(os.Args) < 2 {
		printUsage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	switch cmd {
	case "server":
		if len(os.Args) < 3 || os.Args[2] != "start" {
			fmt.Println("Usage: stitch server start [options]")
			os.Exit(1)
		}
		runServerCmd()
	case "workflows":
		if len(os.Args) < 3 {
			fmt.Println("Usage: stitch workflows <list|get|cancel> [options]")
			os.Exit(1)
		}
		switch os.Args[2] {
		case "list":
			runWorkflowsList()
		case "get":
			runWorkflowsGet()
		case "cancel":
			runWorkflowsCancel()
		default:
			fmt.Println("Unknown workflows command:", os.Args[2])
			os.Exit(1)
		}
	case "api-keys":
		if len(os.Args) < 3 || os.Args[2] != "create" {
			fmt.Println("Usage: stitch api-keys create --tenant <id> --name <label>")
			os.Exit(1)
		}
		runAPIKeysCreate()
	default:
		printUsage()
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`Stitch CLI

Usage:
  stitch server start        Start the Stitch server
  stitch workflows list      List workflows
  stitch workflows get <id>  Get a workflow by ID
  stitch workflows cancel <id> Cancel a workflow
  stitch api-keys create     Create a new API key

Environment Variables:
  STITCH_URL                 Server URL (default: http://localhost:8080)
  STITCH_ADMIN_KEY           API key for authentication`)
}

func getAPIClient() (*http.Client, string, string) {
	url := os.Getenv("STITCH_URL")
	if url == "" {
		url = "http://localhost:8080"
	}
	key := os.Getenv("STITCH_ADMIN_KEY")
	return &http.Client{}, url, key
}

func doReq(req *http.Request, key string) []byte {
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Println("Request failed:", err)
		os.Exit(1)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 400 {
		fmt.Printf("Error %d: %s\n", resp.StatusCode, string(body))
		os.Exit(1)
	}
	return body
}

func runWorkflowsList() {
	_, url, key := getAPIClient()
	status := ""
	for i := 3; i < len(os.Args); i++ {
		if os.Args[i] == "--status" && i+1 < len(os.Args) {
			status = os.Args[i+1]
			i++
		}
	}

	reqURL := url + "/v1/workflows"
	if status != "" {
		reqURL += "?status=" + status
	}

	req, _ := http.NewRequest("GET", reqURL, nil)
	body := doReq(req, key)

	var wfs []map[string]interface{}
	json.Unmarshal(body, &wfs)

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tSTATUS\tCREATED_AT")
	for _, wf := range wfs {
		fmt.Fprintf(w, "%s\t%s\t%s\t%v\n", wf["id"], wf["name"], wf["status"], wf["created_at"])
	}
	w.Flush()
}

func runWorkflowsGet() {
	if len(os.Args) < 4 {
		fmt.Println("Usage: stitch workflows get <id>")
		os.Exit(1)
	}
	id := os.Args[3]
	_, url, key := getAPIClient()

	req, _ := http.NewRequest("GET", url+"/v1/workflows/"+id, nil)
	body := doReq(req, key)

	var out bytes.Buffer
	json.Indent(&out, body, "", "  ")
	fmt.Println(out.String())
}

func runWorkflowsCancel() {
	if len(os.Args) < 4 {
		fmt.Println("Usage: stitch workflows cancel <id>")
		os.Exit(1)
	}
	id := os.Args[3]
	_, url, key := getAPIClient()

	req, _ := http.NewRequest("POST", url+"/v1/workflows/"+id+"/cancel", nil)
	doReq(req, key)
	fmt.Println("Workflow cancelled successfully")
}

func runAPIKeysCreate() {
	tenantID, name := "", ""
	for i := 3; i < len(os.Args); i++ {
		switch os.Args[i] {
		case "--tenant":
			if i+1 < len(os.Args) {
				tenantID = os.Args[i+1]
				i++
			}
		case "--name":
			if i+1 < len(os.Args) {
				name = os.Args[i+1]
				i++
			}
		}
	}
	if tenantID == "" {
		fmt.Println("--tenant is required")
		os.Exit(1)
	}

	_, url, key := getAPIClient()
	payload := map[string]string{"tenant_id": tenantID, "name": name}
	b, _ := json.Marshal(payload)

	req, _ := http.NewRequest("POST", url+"/v1/admin/api-keys", bytes.NewReader(b))
	body := doReq(req, key)

	var out bytes.Buffer
	json.Indent(&out, body, "", "  ")
	fmt.Println(out.String())
}
