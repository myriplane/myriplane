// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package utils

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"

	"crypto/sha256"
	"fmt"

	"github.com/alexedwards/argon2id"
	"github.com/myriplane/log"
	"github.com/zeebo/xxh3"
)

func Keys[K comparable, V any](m map[K]V) []K {
	// Create a slice with a pre-allocated capacity equal to
	// the number of elements in the map to avoid extra allocations.
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

const reStrGetURLPieces = `(http[s]?)\:\/\/([^\/:]+)(?:\:([0-9]+))?(.*)`

var reGetURLPieces *regexp.Regexp

func FormatDuration(d time.Duration) string {
	nanos := float64(d.Nanoseconds())

	switch {
	case nanos < 1_000:
		return fmt.Sprintf("%.0f nanoseconds", nanos)
	case nanos < 1_000_000:
		return fmt.Sprintf("%.2f microseconds", nanos/1_000)
	case nanos < 1_000_000_000:
		return fmt.Sprintf("%.2f milliseconds", nanos/1_000_000)
	case nanos < 60_000_000_000:
		return fmt.Sprintf("%.2f seconds", nanos/1_000_000_000)
	case nanos < 3_600_000_000_000:
		return fmt.Sprintf("%.2f minutes", nanos/60_000_000_000)
	case nanos < 86_400_000_000_000:
		return fmt.Sprintf("%.2f hours", nanos/3_600_000_000_000)
	case nanos < 604_800_000_000_000:
		return fmt.Sprintf("%.2f days", nanos/86_400_000_000_000)
	case nanos < 2_629_746_000_000_000: // Approximate nanoseconds in a month (30.44 days)
		return fmt.Sprintf("%.2f weeks", nanos/604_800_000_000_000)
	case nanos < 31_556_952_000_000_000: // Approximate nanoseconds in a year
		return fmt.Sprintf("%.2f months", nanos/2_629_746_000_000_000)
	default:
		return fmt.Sprintf("%.2f years", nanos/31_556_952_000_000_000)
	}
}

func GetURLPieces(url string) (proto string, host string, port int64, path string) {
	var portStr string
	if reGetURLPieces == nil {
		reGetURLPieces = regexp.MustCompile(reStrGetURLPieces)
	}
	res := reGetURLPieces.FindAllStringSubmatch(url, -1)
	if len(res) > 0 && len(res[0]) > 1 {
		proto = res[0][1]
		host = res[0][2]
		if len(res[0]) > 3 {
			portStr = res[0][3]
			path = res[0][4]
		}
	}
	if len(portStr) > 0 {
		port, _ = strconv.ParseInt(portStr, 10, 0)
	} else {
		port = 80
		if proto == "https" {
			port = 443
		}
	}
	return
}

// SqlStr replace ^ or " with `
func SqlStr(s string) (ret string) {
	ret = strings.ReplaceAll(s, "^", "`")
	ret = strings.ReplaceAll(ret, "\"", "`")
	return
}

func CleanShutdown(exitval int) {
	_ = os.Stderr.Sync()
	_ = os.Stdout.Sync()
	os.Exit(exitval)
}

func GetHostOnly(host string) string {
	// use net.SplitHostPort
	host, _, err := net.SplitHostPort(host)
	if err != nil {
		return host
	}
	return host
	// parts := strings.Split(host, ":")
	// return parts[0]
}

var replaceExecPathRE = regexp.MustCompile(`(?m){{\s*huladir\s*}}`)

func ReadFileFromConfigPath(confpath string, filename string) (ret []byte, err error) {
	// process path
	mypath, err := os.Executable()
	if err != nil {
		return
	}
	mydir := filepath.Dir(mypath)
	//	fpath := strings.ReplaceAll(confpath, "{{huladir}}", mydir)
	fpath := replaceExecPathRE.ReplaceAllString(confpath, mydir)
	final := filepath.Join(fpath, filename)
	//	f, err := os.Open(final)
	ret, err = os.ReadFile(final)
	if err != nil {
		err = fmt.Errorf("error opening file %s: %s", final, err.Error())
		return
	}
	//	defer f.Close()

	return
}

const (
	restrURLPathAlt = `(?:http[s]?\:\/\/)?([^\/]+)(.*)`
)

var reURLPathAlt *regexp.Regexp

func init() {
	reURLPathAlt = regexp.MustCompile(restrURLPathAlt)
}

func GetURLHostPath(path string) (host string, urlpath string) {
	res := reURLPathAlt.FindAllStringSubmatch(path, -1)
	if len(res) > 0 && len(res[0]) > 1 {
		host = res[0][1]
		if len(res[0]) > 2 {
			urlpath = res[0][2]
			// trim the last char of the string if it is a /
			if len(urlpath) > 0 && urlpath[len(urlpath)-1] == '/' {
				urlpath = urlpath[:len(urlpath)-1]
			}
		}
	}
	return
}

// Argon2 is the password hash (key derivation) algorithm we use to store password hasesh.
// ...Establish the parameters to use for Argon2.
// See: https://www.alexedwards.net/blog/how-to-hash-and-verify-passwords-with-argon2-in-go
// Author's default below.
// we don't want to eat this much memory for a password hasher
// so we increase the iterations
// p := &params{
// 	memory:      64 * 1024,
// 	iterations:  3,
// 	parallelism: 2,
// 	saltLength:  16,
// 	keyLength:   32,
// }

var defaultArgon2Params = &argon2id.Params{
	Memory:      16 * 1024,
	Iterations:  12,
	Parallelism: 4,
	SaltLength:  16,
	KeyLength:   48,
}

// Argon2GenerateFromPasswordDefaults is a helper function that uses the default parameters as determined in utils/other.go
func Argon2GenerateFromSecretDefaults(password string) (encodedHash string, err error) {
	return Argon2GenerateFromSecret(password, defaultArgon2Params)
}

// Generagtes an Argon2 hash (key) from a password/secret and parameters.
// See: https://www.alexedwards.net/blog/how-to-hash-and-verify-passwords-with-argon2-in-go
func Argon2GenerateFromSecret(password string, p *argon2id.Params) (hash string, err error) {
	hash, err = argon2id.CreateHash(password, defaultArgon2Params)
	return
}

// secret is the networked hash of the password and
// hash is the stored hash of the password
func Argon2CompareHashAndSecret(secret, hash string) (match bool, err error) {
	match, err = argon2id.ComparePasswordAndHash(secret, hash)
	return
}

// this is a function which hashes a password for use with auth APIs
// It is a sha256 hash of the password.
func GenerateMyriplaneNetworkPassHash(password string) (hash string) {
	sum := sha256.Sum256([]byte(password))
	hash = fmt.Sprintf("%x", sum)
	return
}

// This generate the hash we store in the database. It is built from the sha256 hash of the password
// which is sent to use with auth API. The user should never send their actual password
func GenerateMyriplaneHashFromPlaintextPass(password string) (argonhash string, stringsum string, err error) {
	// we never actually should keep or know the real password - so first we hash it using sha256
	stringsum = GenerateMyriplaneNetworkPassHash(password)
	//fmt.Printf("sha256: %s\n", stringsum)
	// then we hash it using argon2
	argonhash, err = Argon2GenerateFromSecretDefaults(stringsum)
	return
}

func CamelCase(s string) string {
	// Courtesy of https://stackoverflow.com/questions/70083837/how-to-convert-a-string-to-camelcase-in-go
	// Remove all characters that are not alphanumeric or spaces or underscores
	s = regexp.MustCompile("[^a-zA-Z0-9_ ]+").ReplaceAllString(s, "")
	// Replace all underscores with spaces
	s = strings.ReplaceAll(s, "_", " ")
	// Title case s
	s = cases.Title(language.AmericanEnglish, cases.NoLower).String(s)
	// Remove all spaces
	s = strings.ReplaceAll(s, " ", "")
	// Lowercase the first letter
	if len(s) > 0 {
		s = strings.ToLower(s[:1]) + s[1:]
	}
	return s
}

func GenSha256Hash(s string) string {
	h := sha256.New()
	h.Write([]byte(s))
	return fmt.Sprintf("%x", h.Sum(nil))
}

func JsonifyStr(i string) string {
	b, err := json.Marshal(i)
	if err != nil {
		log.Errorf("jsonEscape: error marshalling string: %s", err.Error())
	}
	// DONT Trim the beginning and trailing " character
	return string(b) //string(b[1 : len(b)-1])
}

func FileExists(path string) bool {
	_, err := os.Stat(path)
	if os.IsNotExist(err) {
		return false
	}
	return err == nil
}

func GetJustHost(host string) string {
	// use net.SplitHostPort
	host, _, err := net.SplitHostPort(host)
	if err != nil {
		return host
	}
	return host
	// parts := strings.Split(host, ":")
	// return parts[0]
}

// useful links:
// https://stackoverflow.com/questions/27410764/dial-with-a-specific-address-interface-golang
// https://stackoverflow.com/questions/22751035/golang-distinguish-ipv4-ipv6
func GetInterfaceIpv4Addr(interfaceName string) (addr string, err error) {
	var (
		ief      *net.Interface
		addrs    []net.Addr
		ipv4Addr net.IP
	)
	if ief, err = net.InterfaceByName(interfaceName); err != nil { // get interface
		return
	}
	if addrs, err = ief.Addrs(); err != nil { // get addresses
		return
	}
	for _, addr := range addrs { // get ipv4 address
		if ipv4Addr = addr.(*net.IPNet).IP.To4(); ipv4Addr != nil {
			break
		}
	}
	if ipv4Addr == nil {
		return "", fmt.Errorf("interface %s don't have an ipv4 address", interfaceName)
	}
	return ipv4Addr.String(), nil
}

func ReadCloserToBytes(rc io.ReadCloser) ([]byte, error) {
	defer func() { _ = rc.Close() }() // Ensure the ReadCloser is closed

	// Read all data from the ReadCloser
	data, err := io.ReadAll(rc)
	if err != nil {
		return nil, err
	}

	return data, nil
}

// xxh3-1KB-16
// https://github.com/jacobmarble/go-checksum-benchmark/blob/master/checksum-benchmark_test.go
// https://github.com/Cyan4973/xxHash

func FastHash(data []byte) uint64 {
	return xxh3.Hash(data)
}

// a simple class to print out a tree structure...

// ANSI escape codes for formatting
const (
	ansiReset = "\033[0m"
	ansiBold  = "\033[1m"
)

// TreeNode represents a node in the tree.
type TreeNode struct {
	Value    string
	Children []*TreeNode
	Lines    []string // Additional lines to print at this node's indentation level
	Boxed    bool     // Indicates if the node should be displayed in a box
	Bolded   bool     // Indicates if the node's value should be printed in bold
}

// TreePrinter builds and prints a tree structure, optionally with ASCII branches.
type TreePrinter struct {
	root                 *TreeNode
	stack                []*TreeNode
	ascii                bool
	spaceAfterPrintfNode bool
}

// NewTreePrinter initializes and returns a new TreePrinter instance with the specified root value.
// - `ascii`: Set to true to enable ASCII branch characters, or false for simple indentation.
// - `spaceAfterPrintfNode`: Set to true to add an empty line between PrintfNode lines and the next node.
func NewTreePrinter(rootValue string, ascii bool, spaceAfterPrintfNode bool) *TreePrinter {
	root := &TreeNode{Value: rootValue}
	return &TreePrinter{
		root:                 root,
		stack:                []*TreeNode{root},
		ascii:                ascii,
		spaceAfterPrintfNode: spaceAfterPrintfNode,
	}
}

// PushNode adds a new node as a child of the current node and pushes it onto the stack.
// Accepts a format string and arguments like fmt.Printf.
func (tp *TreePrinter) PushNode(format string, args ...interface{}) {
	value := fmt.Sprintf(format, args...)
	node := &TreeNode{Value: value}
	parent := tp.stack[len(tp.stack)-1]
	parent.Children = append(parent.Children, node)
	tp.stack = append(tp.stack, node)
}

// PopNode pops the current node from the stack, moving back up the tree.
func (tp *TreePrinter) PopNode() {
	if len(tp.stack) > 1 {
		tp.stack = tp.stack[:len(tp.stack)-1]
	}
}

// PrintfNode prints an additional line at the current indentation level.
func (tp *TreePrinter) PrintfNode(format string, args ...interface{}) {
	line := fmt.Sprintf(format, args...)
	currentNode := tp.stack[len(tp.stack)-1]
	currentNode.Lines = append(currentNode.Lines, line)
}

// BoxNode marks the current node to be displayed with a double-line box around its value and PrintfNode lines.
func (tp *TreePrinter) BoxNode() {
	currentNode := tp.stack[len(tp.stack)-1]
	currentNode.Boxed = true
}

// BoldNode marks the current node's value to be printed in bold.
func (tp *TreePrinter) BoldNode() {
	currentNode := tp.stack[len(tp.stack)-1]
	currentNode.Bolded = true
}

// Flush traverses the built tree and prints it with optional ASCII branches.
func (tp *TreePrinter) Flush() {
	fmt.Println(tp.root.Value)
	for i, child := range tp.root.Children {
		isLast := i == len(tp.root.Children)-1
		tp.printNode(child, "", isLast)
	}
}

// printNode is a recursive helper function to print each node with the correct prefix.
func (tp *TreePrinter) printNode(node *TreeNode, prefix string, isTail bool) {
	// Prepare prefixes for the current node and its children
	var nodePrefix string
	var childPrefix string
	var emptyLinePrefix string

	if tp.ascii {
		if isTail {
			fmt.Print(prefix + "└── ")
			nodePrefix = prefix + "    "
			childPrefix = prefix + "    "
			if len(node.Children) > 0 {
				emptyLinePrefix = nodePrefix + "│   "
			} else {
				emptyLinePrefix = nodePrefix + "    "
			}
		} else {
			fmt.Print(prefix + "├── ")
			nodePrefix = prefix + "│   "
			childPrefix = prefix + "│   "
			emptyLinePrefix = nodePrefix
		}
	} else {
		fmt.Print(prefix)
		nodePrefix = prefix + "    "
		childPrefix = prefix + "    "
		emptyLinePrefix = nodePrefix
	}

	// Print the node's value, boxed or bolded if necessary
	if node.Boxed {
		// Collect node.Value and node.Lines into a single slice
		lines := []string{}
		// Apply bold formatting if needed
		if node.Bolded {
			lines = append(lines, ansiBold+node.Value+ansiReset)
		} else {
			lines = append(lines, node.Value)
		}
		lines = append(lines, node.Lines...)

		boxedLines := createBoxedText(lines)
		for i, line := range boxedLines {
			if i == 0 {
				fmt.Println(line)
			} else {
				fmt.Println(nodePrefix + line)
			}
		}
	} else {
		// Apply bold formatting if needed
		if node.Bolded {
			fmt.Println(ansiBold + node.Value + ansiReset)
		} else {
			fmt.Println(node.Value)
		}
		// Print any additional lines at this node's indentation level.
		for _, line := range node.Lines {
			fmt.Println(nodePrefix + line)
		}
	}

	// Add an empty line if the option is enabled and there are lines, and the node is not boxed.
	if tp.spaceAfterPrintfNode && len(node.Lines) > 0 && !node.Boxed {
		fmt.Println(emptyLinePrefix)
	}

	// Recursively print child nodes
	for i, child := range node.Children {
		isLastChild := i == len(node.Children)-1
		tp.printNode(child, childPrefix, isLastChild)
	}
}

// createBoxedText creates a box around the given lines using double-line box drawing characters.
func createBoxedText(lines []string) []string {
	// Calculate the maximum width
	maxWidth := 0
	for _, line := range lines {
		visibleLen := len(stripANSI(line))
		if visibleLen > maxWidth {
			maxWidth = visibleLen
		}
	}

	// Build the top and bottom borders
	top := "╔" + strings.Repeat("═", maxWidth+2) + "╗"
	bottom := "╚" + strings.Repeat("═", maxWidth+2) + "╝"
	boxedLines := []string{top}

	// Build the lines with padding
	for _, line := range lines {
		visibleLen := len(stripANSI(line))
		spaces := strings.Repeat(" ", maxWidth-visibleLen)
		boxedLines = append(boxedLines, fmt.Sprintf("║ %s%s ║", line, spaces))
	}

	boxedLines = append(boxedLines, bottom)
	return boxedLines
}

// stripANSI removes ANSI escape sequences from a string.
func stripANSI(str string) string {
	re := regexp.MustCompile(`\x1b\[[0-9;]*m`)
	return re.ReplaceAllString(str, "")
}

// GetJSONErrorContext returns a detailed error message with the context
// of where the JSON parsing error occurred.
func GetJSONErrorContext(err error, jsonData []byte) string {
	var offset int64
	var syntaxError *json.SyntaxError
	var unmarshalTypeError *json.UnmarshalTypeError

	if errors.As(err, &syntaxError) {
		offset = syntaxError.Offset
	} else if errors.As(err, &unmarshalTypeError) {
		offset = unmarshalTypeError.Offset
	} else {
		// Other types of errors
		return err.Error()
	}

	if offset > 0 {
		// Get a snippet of the JSON data around the error offset
		start := int(offset) - 20
		if start < 0 {
			start = 0
		}
		end := int(offset) + 20
		if end > len(jsonData) {
			end = len(jsonData)
		}

		context := string(jsonData[start:end])
		return fmt.Sprintf("%s at offset %d:\n%s", err.Error(), offset, context)
	} else {
		return err.Error()
	}
}

// FormatJSON attempts to pretty-print the JSON data, even if it's invalid.
func FormatJSON(jsonData []byte) (string, []int) {
	var output bytes.Buffer
	indentLevel := 0
	inString := false
	escapeNext := false
	positions := make([]int, 0, len(jsonData)) // Mapping from output index to input index

	for i := 0; i < len(jsonData); {
		inputIndex := i
		r, size := utf8.DecodeRune(jsonData[i:])
		i += size

		if escapeNext {
			escapeNext = false
			output.WriteRune(r)
			positions = append(positions, inputIndex)
			continue
		}

		if r == '\\' && inString {
			escapeNext = true
			output.WriteRune(r)
			positions = append(positions, inputIndex)
			continue
		}

		if r == '"' {
			inString = !inString
			output.WriteRune(r)
			positions = append(positions, inputIndex)
			continue
		}

		if inString {
			output.WriteRune(r)
			positions = append(positions, inputIndex)
			continue
		}

		switch r {
		case '{', '[':
			output.WriteRune(r)
			positions = append(positions, inputIndex)
			output.WriteByte('\n')
			positions = append(positions, inputIndex)
			indentLevel++
			output.WriteString(strings.Repeat("    ", indentLevel))
			positions = appendPositions(positions, indentLevel*4, inputIndex)
		case '}', ']':
			output.WriteByte('\n')
			positions = append(positions, inputIndex)
			indentLevel--
			if indentLevel < 0 {
				indentLevel = 0
			}
			output.WriteString(strings.Repeat("    ", indentLevel))
			positions = appendPositions(positions, indentLevel*4, inputIndex)
			output.WriteRune(r)
			positions = append(positions, inputIndex)
		case ',':
			output.WriteRune(r)
			positions = append(positions, inputIndex)
			output.WriteByte('\n')
			positions = append(positions, inputIndex)
			output.WriteString(strings.Repeat("    ", indentLevel))
			positions = appendPositions(positions, indentLevel*4, inputIndex)
		case ':':
			output.WriteRune(r)
			positions = append(positions, inputIndex)
			output.WriteByte(' ')
			positions = append(positions, inputIndex)
		case ' ', '\n', '\r', '\t':
			// Skip whitespace characters
		default:
			output.WriteRune(r)
			positions = append(positions, inputIndex)
		}
	}

	return output.String(), positions
}

// appendPositions appends the inputIndex to positions count times.
func appendPositions(positions []int, count int, inputIndex int) []int {
	for i := 0; i < count; i++ {
		positions = append(positions, inputIndex)
	}
	return positions
}

// GetLineAndColumn calculates the line and column number from the offset.
func GetLineAndColumn(text string, offset int) (line int, col int) {
	line = 1
	col = 1
	for i, r := range text {
		if i >= offset {
			break
		}
		if r == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}
	return
}

func PrettyPrintJSONWithErrorMarker(jsonData []byte, offset int64) string {
	formattedJSON, positions := FormatJSON(jsonData)

	// Map the original offset to the formatted JSON offset
	formattedOffset := -1
	for i, pos := range positions {
		if pos >= int(offset)-1 {
			formattedOffset = i
			break
		}
	}
	if formattedOffset == -1 {
		formattedOffset = len(positions) - 1
	}

	// Get line and column number in the formatted JSON
	line, _ := GetLineAndColumn(formattedJSON, formattedOffset)

	// Split the formatted JSON data into lines
	lines := strings.Split(formattedJSON, "\n")

	// Prepare the output buffer
	var output bytes.Buffer

	// Define how many lines before and after the error line to display
	contextLines := 2
	startLine := line - contextLines - 1
	if startLine < 0 {
		startLine = 0
	}
	endLine := line + contextLines
	if endLine > len(lines) {
		endLine = len(lines)
	}

	// Determine the length of the maximum leading whitespace in the context
	maxLeadingWhitespace := 0
	for i := startLine; i < endLine; i++ {
		currentLine := lines[i]
		leadingWhitespace := len(currentLine) - len(strings.TrimLeft(currentLine, " \t"))
		if leadingWhitespace > maxLeadingWhitespace {
			maxLeadingWhitespace = leadingWhitespace
		}
	}

	// Iterate over the lines and build the output
	for i := startLine; i < endLine; i++ {
		currentLine := lines[i]
		lineNumber := i + 1

		// Extract leading whitespace
		leadingWhitespace := ""
		contentStartIndex := 0
		for j, r := range currentLine {
			if r != ' ' && r != '\t' {
				contentStartIndex = j
				break
			}
			leadingWhitespace += string(r)
		}

		// Adjust the leading whitespace to maintain alignment
		var adjustedLeadingWhitespace string
		if lineNumber == line {
			// Insert marker into the leading whitespace without altering alignment
			marker := ">>> "
			adjustedLeadingWhitespace = leadingWhitespace[:maxLeadingWhitespace-len(marker)] + marker
		} else {
			// Pad lines without the marker to align with the marker
			adjustedLeadingWhitespace = leadingWhitespace
		}

		adjustedLine := adjustedLeadingWhitespace + currentLine[contentStartIndex:]
		output.WriteString(fmt.Sprintf("%4d | %s\n", lineNumber, adjustedLine))
	}

	return output.String()
}

// GetJSONErrorContext returns a detailed error message with the context
// of where the JSON parsing error occurred.
func GetJSONErrorContextPretty(err error, jsonData []byte) string {
	var offset int64
	var syntaxError *json.SyntaxError
	var unmarshalTypeError *json.UnmarshalTypeError

	if errors.As(err, &syntaxError) {
		offset = syntaxError.Offset
	} else if errors.As(err, &unmarshalTypeError) {
		offset = unmarshalTypeError.Offset
	} else {
		// Other types of errors
		return err.Error()
	}

	if offset > 0 {
		context := PrettyPrintJSONWithErrorMarker(jsonData, offset)
		return fmt.Sprintf("%s at offset %d:\n%s", err.Error(), offset, context)
	} else {
		return err.Error()
	}
}

// stripCommentLines removes any lines that *begin* with "#"
func StripCommentLinesOfYaml(yamlStr string) string {
	var lines []string
	for _, line := range strings.Split(yamlStr, "\n") {
		trimmed := strings.TrimSpace(line)
		// Skip if it's empty or starts with '#'
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// CreateGoTypeFromProtoAny creates a new instance of the message type
// represented by the Any message and unmarshals the Any into the new instance. If it can't
// find the message type, it returns the original Any. If it encounters an error during unmarshalling
// it returns the error only.
func CreateGoTypeFromProtoAny(anyin *anypb.Any) (obj proto.Message, anyout *anypb.Any, err error) {
	messageName := anyin.MessageName()
	if messageName == "" {
		return nil, anyin, nil
	}

	// Look up the message type in the global registry
	msgType, err := protoregistry.GlobalTypes.FindMessageByName(messageName)
	if err != nil {
		return nil, anyin, err
	}

	// Create a new instance of the message
	msg := msgType.New().Interface()

	// Unmarshal the Any into the new instance
	err = anyin.UnmarshalTo(msg)
	if err != nil {
		return nil, nil, fmt.Errorf("error unmarshalling Any to %s: %v", messageName, err)
	}

	return msg, anyin, nil
}

func GetFirstInCommaDelimitedString(s string) string {
	parts := strings.Split(s, ",")
	if len(parts) == 0 {
		return ""
	}
	return strings.TrimSpace(parts[0])
}
