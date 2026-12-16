// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package testing

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/client/clientset/clientset/typed/apiextensions/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
)

// Configuration variables for binary paths
var (
	myrictlPath   string
	wranglerPath  string
	tmpDir        string
	adminPassword string
	loggedIn      bool
	loginMutex    sync.Mutex
	useColor      bool
)

// Global maps to store cluster information
var (
	clusterKubeconfigs = make(map[string]string) // clusterName -> kubeconfigPath
	clusterClients     = make(map[string]*kubernetes.Clientset)
	clusterMutex       sync.RWMutex
	importedClusters   = make(map[string]bool) // Tracks imported clusters
	importMutex        sync.Mutex              // Protects importedClusters
)

// TestMain sets up command-line flags and runs the tests
func TestMain(m *testing.M) {
	useColorFlag := flag.Bool("color", false, "Enable colorized output")
	flag.StringVar(&myrictlPath, "myrictl-path", "./myrictl", "Path to myrictl binary")
	flag.StringVar(&wranglerPath, "wrangler-path", "./setup.sh", "Path to the wrangler script")
	flag.StringVar(&tmpDir, "tmp-dir", "", "Temporary directory for output-dir and other needs")
	flag.StringVar(&adminPassword, "admin-password", os.Getenv("MYRIPLANE_ADMIN_PASSWORD"), "Admin password for myrictl login")
	flag.Parse()

	// Set the global useColor variable
	useColor = *useColorFlag

	// Set default tmpDir if not provided
	if tmpDir == "" {
		tmpDir = os.TempDir()
	}

	// Ensure tmpDir exists
	if _, err := os.Stat(tmpDir); os.IsNotExist(err) {
		if err := os.MkdirAll(tmpDir, 0755); err != nil {
			fmt.Fprintf(os.Stderr, "Error creating temporary directory: %v\n", err)
			os.Exit(1)
		}
	}

	// Resolve myrictl path relative to repo root if not found
	if _, err := os.Stat(myrictlPath); os.IsNotExist(err) {
		// Try multiple locations: current dir, repo root, testtools parent
		candidates := []string{
			myrictlPath, // original path
		}

		// Get current working directory
		if cwd, err := os.Getwd(); err == nil {
			// Try repo root (assuming we might be in testtools/ or repo root)
			if filepath.Base(cwd) == "testtools" {
				repoRoot := filepath.Dir(cwd)
				candidates = append(candidates, filepath.Join(repoRoot, "myrictl"))
			} else {
				// We might already be at repo root
				candidates = append(candidates, filepath.Join(cwd, "myrictl"))
			}
		}

		// Try each candidate
		for _, candidate := range candidates {
			if absCandidate, err := filepath.Abs(candidate); err == nil {
				if _, err := os.Stat(absCandidate); err == nil {
					myrictlPath = absCandidate
					break
				}
			}
		}
	}

	// Check if myrictl binary exists; skip suite if absent
	if _, err := os.Stat(myrictlPath); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "SKIP: myrictl binary not found at %s\n", myrictlPath)
		os.Exit(0)
	}

	// Resolve wrangler path if not found
	if _, err := os.Stat(wranglerPath); os.IsNotExist(err) {
		// Try multiple locations
		candidates := []string{
			wranglerPath, // original path
		}

		// Get current working directory
		if cwd, err := os.Getwd(); err == nil {
			if filepath.Base(cwd) == "testtools" {
				repoRoot := filepath.Dir(cwd)
				candidates = append(candidates, filepath.Join(repoRoot, "..", "wrangler", "scripts", "setup.sh"))
			} else {
				// Try relative to repo root
				candidates = append(candidates, filepath.Join(cwd, "..", "wrangler", "scripts", "setup.sh"))
			}
		}

		// Try each candidate
		for _, candidate := range candidates {
			if absCandidate, err := filepath.Abs(candidate); err == nil {
				if _, err := os.Stat(absCandidate); err == nil {
					wranglerPath = absCandidate
					break
				}
			}
		}
	}

	// Check if wrangler script exists; skip suite if absent
	if _, err := os.Stat(wranglerPath); os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "SKIP: wrangler script not found at %s\n", wranglerPath)
		os.Exit(0)
	}

	// Validate admin password; skip suite if not provided
	if adminPassword == "" {
		fmt.Fprintf(os.Stderr, "SKIP: admin password not provided (use --admin-password or MYRIPLANE_ADMIN_PASSWORD env var)\n")
		os.Exit(0)
	}

	// Run the tests if binaries exist
	code := m.Run()
	ShutdownTests()
	os.Exit(code)
}

// ClusterConfig defines parameters for creating a cluster with Wrangler
type ClusterConfig struct {
	Prefix      string // Cluster prefix, used as the <prefix> argument
	NumMasters  int    // Number of master nodes (--num-masters)
	NumWorkers  int    // Number of worker nodes (--num-workers)
	CPUs        string // CPU count for nodes (--cpu)
	Memory      string // Memory for nodes in GB (--memory)
	Disk        string // Root disk size (--disk), optional
	TargetHosts string // Target hosts (--target-hosts), optional
	OutputDir   string // Directory for output files (--output-dir)
}

// TestCase defines a test case combining cluster creation and Myriplane testing
type TestCase struct {
	Name     string
	Clusters []ClusterConfig
	// the specific command to run
	Command               string
	WaitForStatus         bool
	ImportCluster         bool // Optional flag to import clusters into Myriplane
	IgnoreAlreadyImported bool // Optional flag to ignore "already imported" errors
	Verifications         []Verification
}

// Verification interface for checking cluster state
type Verification interface {
	Verify(clusterClients map[string]*kubernetes.Clientset) error
}

// PodExistsVerification checks if a pod exists
type PodExistsVerification struct {
	ClusterName string
	Namespace   string
	PodName     string
}

// NamespaceExistsVerification checks if a namespace exists
type NamespaceExistsVerification struct {
	ClusterName string
	Namespace   string
}

// CRDExistsVerification checks if a CRD exists
type CRDExistsVerification struct {
	ClusterName string
	CRDName     string
}

// loginToMyriplane performs the myrictl login admin command with password input
func loginToMyriplane(t *testing.T) error {
	loginMutex.Lock()
	defer loginMutex.Unlock()

	if loggedIn {
		t.Log("Already logged in to Myriplane")
		return nil
	}

	t.Log("Logging in to Myriplane as admin")
	cmd := exec.Command(myrictlPath, "login", "admin")

	// Set up stdin for password input
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("failed to get stdin pipe: %v", err)
	}

	// Capture stdout and stderr for logging
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	// Start the command
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start login command: %v", err)
	}

	// Write the password to stdin and close the pipe
	if _, err := stdin.Write([]byte(adminPassword + "\n")); err != nil {
		return fmt.Errorf("failed to write password: %v", err)
	}
	if err := stdin.Close(); err != nil {
		return fmt.Errorf("failed to close stdin: %v", err)
	}

	// Wait for the command to complete
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("login failed: %v\nStdout: %s\nStderr: %s", err, stdout.String(), stderr.String())
	}

	t.Logf("Login successful: %s", stdout.String())
	loggedIn = true
	return nil
}

// importCluster runs the import-cluster command and polls its status until completion
func importCluster(t *testing.T, clusterName, kubeconfigPath string, ignoreAlreadyImported bool) error {
	// Run the import-cluster command
	cmd := exec.Command(myrictlPath, "--admin", "-g", "import-cluster", kubeconfigPath, "--cluster-name", clusterName)
	output, err := cmd.CombinedOutput()
	outputStr := string(output)

	// Check for "already imported" error when ignoreAlreadyImported is true
	if err != nil && ignoreAlreadyImported &&
		(strings.Contains(outputStr, "cluster already imported") ||
			strings.Contains(outputStr, "code = AlreadyExists")) {
		t.Logf("Cluster %s was already imported, continuing as requested", clusterName)
		return nil
	}

	if err != nil {
		return fmt.Errorf("failed to run import-cluster (command: %s): %v\nOutput: %s", cmd.String(), err, outputStr)
	}
	t.Logf("Import command output: %s", outputStr)

	// Extract req_id from the output
	re := regexp.MustCompile(`req_id:"([a-f0-9\-]+)"`)
	match := re.FindStringSubmatch(outputStr)
	if len(match) < 2 {
		return fmt.Errorf("failed to extract req_id from output: %s", outputStr)
	}
	reqID := match[1]
	t.Logf("Found req_id: %s", reqID)

	// Poll the status with a timeout
	timeout := time.After(5 * time.Minute)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-timeout:
			return fmt.Errorf("timeout waiting for import to complete for req_id %s", reqID)
		case <-ticker.C:
			status, err := getReqStatus(reqID)
			if err != nil {
				return fmt.Errorf("failed to get status for req_id %s: %v", reqID, err)
			}

			switch status {
			case 1:
				t.Logf("Import successful for cluster %s with req_id %s", clusterName, reqID)
				return nil
			case 0:
				t.Logf("Import still pending for req_id %s, status: %d", reqID, status)
				continue
			default:
				return fmt.Errorf("import failed for req_id %s with status %d", reqID, status)
			}
		}
	}
}

// checkClusterExist verifies connectivity to the cluster using the Kubeconfig file
func checkClusterExist(kubeconfigPath string) error {
	// Build the config from the Kubeconfig file
	config, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath)
	if err != nil {
		return fmt.Errorf("failed to build config from Kubeconfig file: %v", err)
	}

	// Create a clientset
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return fmt.Errorf("failed to create Kubernetes clientset: %v", err)
	}

	// Attempt to list pods in the default namespace to check connectivity
	_, err = clientset.CoreV1().Pods("default").List(context.TODO(), metav1.ListOptions{Limit: 1})
	if err != nil {
		return fmt.Errorf("failed to connect to cluster: %v", err)
	}

	return nil
}

// createCluster checks if the Kubeconfig file exists; if it does, checks connectivity; otherwise, creates the cluster
func createCluster(t *testing.T, config ClusterConfig) (string, error) {
	if config.OutputDir == "" {
		config.OutputDir = tmpDir
	}

	// Construct the Kubeconfig file path
	kubeconfigPath := filepath.Join(config.OutputDir, config.Prefix+"-kmaster1")

	// Check if the Kubeconfig file already exists
	if _, err := os.Stat(kubeconfigPath); err == nil {
		t.Logf("Kubeconfig file exists for cluster %s, checking connectivity", config.Prefix)
		if err := checkClusterExist(kubeconfigPath); err != nil {
			return "", fmt.Errorf("cluster %s Kubeconfig exists but connectivity check failed: %v", config.Prefix, err)
		}
		t.Logf("Cluster %s is up and reachable", config.Prefix)
		return kubeconfigPath, nil
	} else if !os.IsNotExist(err) {
		// If there's an error other than "file not found", return it
		return "", fmt.Errorf("failed to check Kubeconfig file existence: %v", err)
	}

	// Kubeconfig file does not exist, proceed to create the cluster
	t.Logf("Kubeconfig file does not exist for cluster %s, creating cluster", config.Prefix)

	// Build the command arguments
	cmdArgs := []string{
		wranglerPath,
		"--num-masters", fmt.Sprintf("%d", config.NumMasters),
		"--num-workers", fmt.Sprintf("%d", config.NumWorkers),
		"--cpu", config.CPUs,
		"--memory", config.Memory,
		"--output-dir", config.OutputDir,
		"--output-dir-kubeconfig", config.OutputDir,
		"--target-hosts", "H93",
	}

	if config.Disk != "" {
		cmdArgs = append(cmdArgs, "--disk", config.Disk)
	}
	if config.TargetHosts != "" {
		cmdArgs = append(cmdArgs, "--target-hosts", config.TargetHosts)
	}
	cmdArgs = append(cmdArgs, config.Prefix)

	// Create the command
	cmd := exec.Command("/bin/bash", cmdArgs...)

	// Set up pipes for stdout and stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("failed to get stdout pipe: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", fmt.Errorf("failed to get stderr pipe: %v", err)
	}

	// Start the command
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("failed to start wrangler: %v", err)
	}

	// Use a WaitGroup to synchronize output handling
	var wg sync.WaitGroup
	wg.Add(2)

	// Function to read and log output with prefix
	logOutput := func(r io.Reader, prefix string) {
		defer wg.Done()
		scanner := bufio.NewScanner(r)
		for scanner.Scan() {
			t.Logf("%s %s", prefix, scanner.Text())
		}
		if err := scanner.Err(); err != nil {
			t.Errorf("Error reading output: %v", err)
		}
	}

	// Launch goroutines to handle stdout and stderr concurrently
	go logOutput(stdout, "WRANGLER: ")
	go logOutput(stderr, "WRANGLER (stderr): ")

	// Wait for the command to complete
	if err := cmd.Wait(); err != nil {
		return "", fmt.Errorf("wrangler failed: %v", err)
	}

	// Wait for all output to be processed
	wg.Wait()

	// Check for the Kubeconfig file and return its path
	if _, err := os.Stat(kubeconfigPath); os.IsNotExist(err) {
		return "", fmt.Errorf("KUBECONFIG file not found at %s after creation", kubeconfigPath)
	}

	return kubeconfigPath, nil
}

var (
	apiURL, apiToken string
)

func getMyriEnv() (string, string, error) {
	if apiURL != "" && apiToken != "" {
		return apiURL, apiToken, nil
	}

	cmd := exec.Command(myrictlPath, "--admin", "get-env")
	output, err := cmd.Output()
	if err != nil {
		return "", "", fmt.Errorf("failed to run get-env: %v", err)
	}
	lines := strings.Split(string(output), "\n")
	var apiURL, apiToken string
	for _, line := range lines {
		if strings.HasPrefix(line, "MYRI_API_URL=") {
			apiURL = strings.Trim(strings.TrimPrefix(line, "MYRI_API_URL="), "\"")
		} else if strings.HasPrefix(line, "MYRI_API_TOKEN=") {
			apiToken = strings.Trim(strings.TrimPrefix(line, "MYRI_API_TOKEN="), "\"")
		}
	}

	if apiURL == "" || apiToken == "" {
		return "", "", fmt.Errorf("MYRI_API_URL or MYRI_API_TOKEN not found in get-env output")
	}

	return apiURL, apiToken, nil
}

// getReqStatus retrieves the status of a request using the provided req_id
func getReqStatus(reqID string) (uint32, error) {
	apiURL, apiToken, err := getMyriEnv()
	if err != nil {
		return 0, fmt.Errorf("failed to get MYRI_API_URL and MYRI_API_TOKEN: %v", err)
	}

	url := apiURL + "/api/v1/status/apireq"
	payload := map[string][]string{"uuids": {reqID}}
	payloadBytes, err := json.Marshal(payload)
	if err != nil {
		return 0, fmt.Errorf("failed to marshal payload: %v", err)
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(payloadBytes))
	if err != nil {
		return 0, fmt.Errorf("failed to create request: %v", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", apiToken)

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to send request: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("received non-200 response: %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, fmt.Errorf("failed to read response body: %v", err)
	}

	var responseMap map[string]any
	if err := json.Unmarshal(body, &responseMap); err != nil {
		return 0, fmt.Errorf("failed to unmarshal response as JSON: %v\nBody: %s", err, string(body))
	}
	fmt.Printf("hey buddy response %v", responseMap)
	statusArray, ok := responseMap["status"].([]any)
	if !ok || len(statusArray) == 0 {
		return 0, fmt.Errorf("no status found for req_id %s", reqID)
	}

	statusObj, ok := statusArray[0].(map[string]any)
	if !ok {
		return 0, fmt.Errorf("invalid status object format for req_id %s", reqID)
	}

	// Extract the status value
	statusVal, ok := statusObj["status"].(float64)
	if !ok {
		return 0, fmt.Errorf("invalid status value format for req_id %s", reqID)
	}

	return uint32(statusVal), nil
}

// checkPodExists verifies pod existence
func checkPodExists(client *kubernetes.Clientset, namespace, podName string) error {
	_, err := client.CoreV1().Pods(namespace).Get(context.TODO(), podName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("pod %s not found in namespace %s: %v", podName, namespace, err)
	}
	return nil
}

// checkNamespaceExists verifies namespace existence
func checkNamespaceExists(client *kubernetes.Clientset, namespace string) error {
	_, err := client.CoreV1().Namespaces().Get(context.TODO(), namespace, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("namespace %s not found: %v", namespace, err)
	}
	return nil
}

// checkCRDExists verifies CRD existence
func checkCRDExists(client apiextensionsv1.ApiextensionsV1Interface, crdName string) error {
	_, err := client.CustomResourceDefinitions().Get(context.TODO(), crdName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("CRD %s not found: %v", crdName, err)
	}
	return nil
}

// Verify for PodExistsVerification
func (v PodExistsVerification) Verify(clusterClients map[string]*kubernetes.Clientset) error {
	client, ok := clusterClients[v.ClusterName]
	fmt.Printf("client: %v\n", client)
	if !ok {
		PrintFAILED("Cluster %s not found", v.ClusterName)
		return fmt.Errorf("cluster %s not found", v.ClusterName)
	}
	err := checkPodExists(client, v.Namespace, v.PodName)
	if err == nil {
		PrintOK("Pod %s exists in namespace %s", v.PodName, v.Namespace)
	} else {
		PrintFAILED("Pod %s does not exist in namespace %s: %v", v.PodName, v.Namespace, err)
	}
	return err
}

// Verify for NamespaceExistsVerification
func (v NamespaceExistsVerification) Verify(clusterClients map[string]*kubernetes.Clientset) error {
	client, ok := clusterClients[v.ClusterName]
	if !ok {
		PrintFAILED("Cluster %s not found", v.ClusterName)
		return fmt.Errorf("cluster %s not found", v.ClusterName)
	}
	err := checkNamespaceExists(client, v.Namespace)
	if err == nil {
		PrintOK("Namespace %s exists", v.Namespace)
	} else {
		PrintFAILED("Namespace %s does not exist: %v", v.Namespace, err)
	}
	return err
}

// Verify for CRDExistsVerification
func (v CRDExistsVerification) Verify(clusterClients map[string]*kubernetes.Clientset) error {
	_, ok := clusterClients[v.ClusterName]
	if !ok {
		PrintFAILED("Cluster %s not found", v.ClusterName)
		return fmt.Errorf("cluster %s not found", v.ClusterName)
	}
	config, err := clientcmd.BuildConfigFromFlags("", clusterKubeconfigs[v.ClusterName])
	if err != nil {
		PrintFAILED("Failed to build config: %v", err)
		return fmt.Errorf("failed to build config: %v", err)
	}
	apiextensionsClient, err := apiextensionsv1.NewForConfig(config)
	if err != nil {
		PrintFAILED("Failed to create apiextensions client: %v", err)
		return fmt.Errorf("failed to create apiextensions client: %v", err)
	}
	err = checkCRDExists(apiextensionsClient, v.CRDName)
	if err == nil {
		PrintOK("CRD %s exists", v.CRDName)
	} else {
		PrintFAILED("CRD %s does not exist: %v", v.CRDName, err)
	}
	return err
}

// parseReqID extracts the request ID from Myriplane command output
func parseReqID(output string) string {
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		if strings.Contains(line, "req_id:") {
			parts := strings.Split(line, "req_id:\"")
			if len(parts) > 1 {
				return strings.Split(parts[1], "\"")[0]
			}
		}
		if strings.Contains(line, "reqId:") {
			parts := strings.Split(line, "reqId:\"")
			if len(parts) > 1 {
				return strings.Split(parts[1], "\"")[0]
			}
		}
	}
	return ""
}

// RunTest executes the combined test case
func RunTest(t *testing.T, testCase TestCase) {
	// Ensure login happens before any myrictl commands
	if err := loginToMyriplane(t); err != nil {
		t.Fatalf("Failed to login to Myriplane: %v", err)
	}

	// Step 1: Manage clusters
	for _, clusterConfig := range testCase.Clusters {
		clusterName := clusterConfig.Prefix

		// Check if cluster already exists (read lock)
		clusterMutex.RLock()
		kubeconfigPath, exists := clusterKubeconfigs[clusterName]
		clusterMutex.RUnlock()
		var err error
		if exists {
			t.Logf("Cluster %s already exists, using KUBECONFIG %s", clusterName, kubeconfigPath)
		} else {
			t.Logf("Creating cluster %s", clusterName)
			kubeconfigPath, err = createCluster(t, clusterConfig)
			if err != nil {
				t.Fatalf("Failed to create cluster %s: %v", clusterName, err)
			}

			// Create Kubernetes client
			config, err := clientcmd.BuildConfigFromFlags("", kubeconfigPath)
			if err != nil {
				t.Fatalf("Failed to build config for cluster %s: %v", clusterName, err)
			}
			client, err := kubernetes.NewForConfig(config)
			if err != nil {
				t.Fatalf("Failed to create client for cluster %s: %v", clusterName, err)
			}

			// Store cluster details (write lock)
			clusterMutex.Lock()
			clusterKubeconfigs[clusterName] = kubeconfigPath
			clusterClients[clusterName] = client
			clusterMutex.Unlock()
			t.Logf("Cluster %s created with KUBECONFIG %s", clusterName, kubeconfigPath)
		}

		// Import cluster if requested and not already imported
		if testCase.ImportCluster {
			importMutex.Lock()
			if !importedClusters[clusterName] {
				if err := importCluster(t, clusterName, kubeconfigPath, testCase.IgnoreAlreadyImported); err != nil {
					t.Fatalf("Failed to import cluster %s: %v", clusterName, err)
				}
				importedClusters[clusterName] = true
			} else {
				t.Logf("Cluster %s already imported", clusterName)
			}
			importMutex.Unlock()
		}
	}

	t.Logf("Running command: %s", testCase.Command)
	cmd := exec.Command("bash", "-c", testCase.Command)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("Failed to run command: %v\nOutput: %s", err, out.String())
	}
	t.Logf("Command output: %s", out.String())

	// Step 3: Wait for status if required
	if testCase.WaitForStatus {
		reqID := parseReqID(out.String())
		if reqID == "" {
			t.Fatal("Failed to parse req_id")
		}

		timeout := time.After(5 * time.Minute)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		n := 0
	LoopForReq:
		for {
			select {
			case <-timeout:
				t.Fatal("Status polling timed out after 5 minutes")
			case <-ticker.C:
				var status uint32
				var err error
				n++
				t.Logf("Checking status for req_id: %s, attempt %d, last status: %d", reqID, n, status)
				status, err = getReqStatus(reqID)
				if err != nil {
					t.Fatalf("Failed to get status: %v", err)
				}
				if status == 1 {
					break LoopForReq
				}
			}
		}
	}

	// Step 4: Perform verifications (read lock)
	clusterMutex.RLock()
	defer clusterMutex.RUnlock()
	for i, verification := range testCase.Verifications {
		t.Logf("Running verification %d", i+1)
		if err := verification.Verify(clusterClients); err != nil {
			t.Errorf("Verification %d failed: %v", i+1, err)
		} else {
			t.Logf("Verification %d passed", i+1)
		}
	}
}

// ShutdownTests destroys all created clusters
func ShutdownTests() {
	clusterMutex.Lock()
	defer clusterMutex.Unlock()

	for clusterName := range clusterKubeconfigs {
		fmt.Printf("Destroying cluster %s\n", clusterName)
		// Placeholder for actual destruction command (e.g., wrangler --destroy <clusterName>)
		// if err := destroyCluster(clusterName); err != nil {
		//     fmt.Printf("Failed to destroy cluster %s: %v\n", clusterName, err)
		// }
	}
	// Reset maps
	clusterKubeconfigs = make(map[string]string)
	clusterClients = make(map[string]*kubernetes.Clientset)
}

// Sample test case
func TestCreateAndManageCluster(t *testing.T) {
	pwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Failed to get current working directory: %v", err)
	}
	testCase := TestCase{
		Name: "Create and Manage Cluster",
		Clusters: []ClusterConfig{
			{
				Prefix:     "testcluster1",
				NumMasters: 1,
				NumWorkers: 2,
				CPUs:       "2",
				Memory:     "2",
				OutputDir:  "/tmp/myriplane-test",
			},
		},
		Command:               fmt.Sprintf("%s --admin -g apply %s/create-tenant-1.yaml", myrictlPath, pwd),
		WaitForStatus:         true,
		ImportCluster:         true, // Enable cluster import
		IgnoreAlreadyImported: true, // Optional flag to ignore "already imported" errors
		Verifications: []Verification{
			TenantAndVcVerification{
				TenantName:  "testTenant1",
				VCName:      "vc-testtenant1-1",
				ClusterName: "testcluster1",
			},
			// PodExistsVerification{
			// 	ClusterName: "testcluster1",
			// 	Namespace:   "default",
			// 	PodName:     "some-pod",
			// },
			// NamespaceExistsVerification{
			// 	ClusterName: "testcluster1",
			// 	Namespace:   "some-namespace",
			// },
		},
	}
	RunTest(t, testCase)
}
