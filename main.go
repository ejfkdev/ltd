// Command ltd downloads an llms.txt documentation index and saves the
// referenced markdown files in a layout derived from the document headings.
//
//	ltd https://code.claude.com/docs/llms.txt
//
// Flags:
//
//	-o string   output directory (created if missing; used as-is if it exists).
//	            Default: the sanitized first-level heading, e.g. "Claude Code Docs".
//	-j int      number of concurrent downloads (default 8).
//	-sep string separator joining heading parts into flat-mode file names
//	            (default "  ", two spaces).
//	-tree       keep the heading hierarchy as nested directories instead of
//	            the default flat layout.
package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------------------------------------------------------------------------
// Sanitization — every heading and file name goes through here so the result
// is a legal path segment on Windows, Linux and macOS.
// ---------------------------------------------------------------------------

const maxSegmentBytes = 120

// Reserved on Windows regardless of extension (CON, PRN, …, COM1, LPT1 …).
var reservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true,
	"COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true,
	"LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

var (
	reControl      = regexp.MustCompile(`[\x00-\x1F\x7F]`)
	reInvalidChar  = regexp.MustCompile(`[<>:"/\\|?*]`)
	reSpaces       = regexp.MustCompile(` +`)
	reAngleSummary = regexp.MustCompile(`(?s)<details>\s*<summary>\s*(.*?)\s*</summary>\s*</details>`)
)

// sanitizeSegment turns arbitrary heading text into a single legal path
// segment. Never returns an empty string.
func sanitizeSegment(raw string) string {
	s := strings.TrimSpace(raw)
	if m := reAngleSummary.FindStringSubmatch(s); m != nil {
		s = strings.TrimSpace(m[1])
	}
	s = strings.ReplaceAll(s, ":::", "")
	s = strings.ReplaceAll(s, "\u200b", "") // zero-width space
	s = reControl.ReplaceAllString(s, "")
	s = reInvalidChar.ReplaceAllString(s, "_")
	s = reSpaces.ReplaceAllString(s, " ")
	s = strings.Trim(s, " .") // trailing dot/space is illegal on Windows

	base := strings.TrimSuffix(strings.TrimSuffix(s, ".md"), ".txt")
	if reservedNames[strings.ToUpper(base)] {
		s = "_" + s
	}
	if s == "" {
		s = "untitled"
	}
	if len(s) > maxSegmentBytes {
		s = strings.TrimRight(s[:maxSegmentBytes], " .")
		if s == "" {
			s = "untitled"
		}
	}
	return s
}

// sanitizeFileName turns a document title into a legal file name ending in
// .md. Titles that already carry the extension are not doubled ("x.md" stays
// "x.md", not "x.md.md").
func sanitizeFileName(raw string) string {
	name := strings.TrimSpace(raw)
	name = strings.TrimSuffix(name, ".md")
	if name == "" {
		name = "untitled"
	}
	return sanitizeSegment(name) + ".md"
}

// sanitizeSeparator validates a user-supplied flat-mode separator. It may
// contain anything except path separators, drive letters' colon, or control
// characters — those would break the file name or escape the output dir.
func sanitizeSeparator(sep string) (string, error) {
	if sep == "" {
		return "", errors.New("separator must not be empty")
	}
	if strings.ContainsAny(sep, `/\:*?"<>|`) {
		return "", fmt.Errorf("separator %q contains characters that are illegal in file names", sep)
	}
	if reControl.MatchString(sep) {
		return "", errors.New("separator contains control characters")
	}
	return sep, nil
}

// ---------------------------------------------------------------------------
// llms.txt parsing
// ---------------------------------------------------------------------------

// docLink is one "- [Title](href): description" list item.
type docLink struct {
	title string // link text, e.g. "Overview"
	href  string // e.g. "https://code.claude.com/docs/en/overview.md" or "./x.md"
}

// heading is one markdown heading and the documents listed directly under it.
type heading struct {
	level    int
	text     string
	links    []docLink
	children []*heading
}

// find returns the first heading (depth-first) whose links contain href.
func (h *heading) find(href string) *heading {
	for _, l := range h.links {
		if l.href == href {
			return h
		}
	}
	for _, c := range h.children {
		if found := c.find(href); found != nil {
			return found
		}
	}
	return nil
}

// headingPath returns the chain of heading texts from the root down to h,
// inclusive of both.
func headingPath(root, h *heading) []string {
	var walk func(*heading, []string) []string
	walk = func(n *heading, acc []string) []string {
		acc = append(acc, n.text)
		if n == h {
			return acc
		}
		for _, c := range n.children {
			if p := walk(c, acc); p != nil {
				return p
			}
		}
		return nil
	}
	return walk(root, nil)
}

// headingPathBelowRoot returns the chain of heading texts below the root
// (H1 excluded), from the first sub-heading down to h.
func headingPathBelowRoot(root, h *heading) []string {
	full := headingPath(root, h)
	if len(full) > 0 {
		return full[1:] // drop the H1 / root text
	}
	return nil
}

var (
	reHeading = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	reItem    = regexp.MustCompile(`^\s*-\s+\[([^\]]*)\]\(([^)\s]+)\)`)
)

// parseLLMsTXT extracts the first "# " title and builds the heading tree,
// attaching every "- [x](y)" list item to its nearest heading. Items before
// any heading stay attached to the synthetic root (level 0).
func parseLLMsTXT(data []byte) (title string, root *heading) {
	root = &heading{level: 0}
	stack := []*heading{root} // headings seen so far, outermost first

	for _, line := range strings.Split(string(data), "\n") {
		if m := reHeading.FindStringSubmatch(line); m != nil {
			level := len(m[1])
			text := strings.TrimSpace(m[2])
			if level == 1 && title == "" {
				title = text // the H1 names the whole document; it is the root
				root.text = text
				stack = []*heading{root}
				continue
			}
			h := &heading{level: level, text: text}
			for len(stack) > 1 && stack[len(stack)-1].level >= level {
				stack = stack[:len(stack)-1]
			}
			parent := stack[len(stack)-1]
			parent.children = append(parent.children, h)
			stack = append(stack, h)
			continue
		}
		if m := reItem.FindStringSubmatch(line); m != nil {
			link := docLink{title: strings.TrimSpace(m[1]), href: strings.TrimSpace(m[2])}
			stack[len(stack)-1].links = append(stack[len(stack)-1].links, link)
		}
	}
	return title, root
}

// ---------------------------------------------------------------------------
// Index resolution
// ---------------------------------------------------------------------------

// resolvedIndex is the parsed source document plus where it came from.
type resolvedIndex struct {
	data     []byte
	isURL    bool
	baseURL  *url.URL // for remote indexes: scheme://host (hrefs resolve against it)
	baseDir  string   // for local indexes: directory of the file
	origin   string   // for remote: scheme://host/path-dir prefix for same-origin hrefs
}

func resolveIndex(source string) (*resolvedIndex, error) {
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		u, err := url.Parse(source)
		if err != nil {
			return nil, fmt.Errorf("invalid URL %q: %w", source, err)
		}
		req, err := http.NewRequest(http.MethodGet, source, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "ltd/1.0")
		client := &http.Client{Timeout: 120 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("fetch index: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("fetch index: %s", resp.Status)
		}
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("read index: %w", err)
		}
		return &resolvedIndex{
			data:    data,
			isURL:   true,
			baseURL: u,
			origin:  u.Scheme + "://" + u.Host,
		}, nil
	}

	data, err := os.ReadFile(source)
	if err != nil {
		return nil, fmt.Errorf("read index: %w", err)
	}
	return &resolvedIndex{data: data, baseDir: filepath.Dir(source)}, nil
}

// resolveDocURL turns a link href into an absolute download URL. Relative
// hrefs are resolved against the index location.
func (ri *resolvedIndex) resolveDocURL(href string) (string, error) {
	if strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://") {
		return href, nil
	}
	if ri.isURL {
		// Same-origin absolute path, or a path relative to the index file.
		ref, err := ri.baseURL.Parse(href)
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", href, err)
		}
		return ref.String(), nil
	}
	// Local index: relative to the index file's directory.
	return filepath.Join(ri.baseDir, href), nil
}

// ---------------------------------------------------------------------------
// Layout planning
// ---------------------------------------------------------------------------

// plannedDoc is one document ready to be downloaded and stored.
type plannedDoc struct {
	title    string
	url      string // absolute download URL
	segments []string
	fileName string
}

// planLayout maps every parsed link onto a target path under the output root.
//
//	tree mode: <root>/<heading1>/<heading2>/…/<title>.md — a heading directory
//	          only exists because a document lands directly inside it.
//	flat mode: <root>/<heading1  heading2 … title>.md — one directory, the
//	          heading chain and the document title joined by sep.
func planLayout(links []docLink, root *heading, tree bool, sep string) []plannedDoc {
	out := make([]plannedDoc, 0, len(links))
	for _, link := range links {
		h := root.find(link.href)

		var segments []string
		var fileName string
		if tree {
			if h != nil {
				// Tree mode: skip the root (H1) — the output directory is
				// already named after it.
				segments = headingPathBelowRoot(root, h)
			}
			for i, s := range segments {
				segments[i] = sanitizeSegment(s)
			}
			fileName = sanitizeFileName(link.title)
		} else {
			parts := []string{}
			if h != nil {
				// Flat mode: skip the root (H1) — the output directory is
				// already named after it.
				parts = headingPathBelowRoot(root, h)
			}
			parts = append(parts, link.title)
			// Sanitize each part so no part can smuggle path characters, then
			// join with the (already validated) separator.
			clean := make([]string, len(parts))
			for i, p := range parts {
				clean[i] = sanitizeSegment(p)
			}
			joined := strings.Join(clean, sep)
			joined = strings.TrimSpace(joined)
			joined = strings.TrimSuffix(joined, ".md")
			if joined == "" {
				joined = "untitled"
			}
			fileName = joined + ".md"
		}
		out = append(out, plannedDoc{title: link.title, url: link.href, segments: segments, fileName: fileName})
	}
	return out
}

// ---------------------------------------------------------------------------
// Downloading
// ---------------------------------------------------------------------------

type downloadOutcome struct {
	doc    plannedDoc
	path   string
	err    error
	reused bool
}

func downloadAll(docs []plannedDoc, root string, conc int, ri *resolvedIndex) []downloadOutcome {
	outcomes := make([]downloadOutcome, len(docs))
	client := &http.Client{Timeout: 120 * time.Second}
	sem := make(chan struct{}, conc)
	var wg sync.WaitGroup

	for i := range docs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			doc := docs[i]
			target := filepath.Join(append([]string{root}, append(append([]string{}, doc.segments...), doc.fileName)...)...)

			// Skip work when the file is already present.
			if fi, err := os.Stat(target); err == nil && fi.Size() > 0 {
				outcomes[i] = downloadOutcome{doc: doc, path: target, reused: true}
				return
			}

			absURL, err := ri.resolveDocURL(doc.url)
			if err != nil {
				outcomes[i] = downloadOutcome{doc: doc, err: err}
				return
			}

			var body []byte
			if strings.HasPrefix(absURL, "http://") || strings.HasPrefix(absURL, "https://") {
				body, err = fetchURL(client, absURL)
			} else {
				body, err = os.ReadFile(absURL)
			}
			if err != nil {
				outcomes[i] = downloadOutcome{doc: doc, err: fmt.Errorf("%s: %w", doc.url, err)}
				return
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				outcomes[i] = downloadOutcome{doc: doc, err: err}
				return
			}
			if err := os.WriteFile(target, body, 0o644); err != nil {
				outcomes[i] = downloadOutcome{doc: doc, err: err}
				return
			}
			outcomes[i] = downloadOutcome{doc: doc, path: target}
		}(i)
	}
	wg.Wait()
	return outcomes
}

func fetchURL(client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ltd/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", resp.Status)
	}
	return io.ReadAll(resp.Body)
}

// ---------------------------------------------------------------------------
// main
// ---------------------------------------------------------------------------

const repoURL = "https://github.com/ejfkdev/ltd"

// parseArgs parses flags and positional arguments in any order, supporting
// forms like `ltd url -j 32`, `ltd -j 32 url`, `ltd dir url -tree`.
func parseArgs(argv []string) (outDir string, conc int, sep string, tree bool, positional []string, err error) {
	conc = 16
	sep = "  "
	for i := 0; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-h" || a == "--help":
			usage()
			os.Exit(0)
		case a == "-tree" || a == "--tree":
			tree = true
		case strings.HasPrefix(a, "-o="):
			outDir = strings.TrimPrefix(a, "-o=")
		case a == "-o" || a == "--o":
			if i+1 >= len(argv) {
				return "", 0, "", false, nil, fmt.Errorf("flag -o requires a value")
			}
			i++
			outDir = argv[i]
		case strings.HasPrefix(a, "-j="):
			n, err := strconv.Atoi(strings.TrimPrefix(a, "-j="))
			if err != nil {
				return "", 0, "", false, nil, fmt.Errorf("invalid -j value %q", a)
			}
			conc = n
		case a == "-j" || a == "--j":
			if i+1 >= len(argv) {
				return "", 0, "", false, nil, fmt.Errorf("flag -j requires a value")
			}
			i++
			n, err := strconv.Atoi(argv[i])
			if err != nil {
				return "", 0, "", false, nil, fmt.Errorf("invalid -j value %q", argv[i])
			}
			conc = n
		case strings.HasPrefix(a, "-sep="):
			sep = strings.TrimPrefix(a, "-sep=")
		case a == "-sep" || a == "--sep":
			if i+1 >= len(argv) {
				return "", 0, "", false, nil, fmt.Errorf("flag -sep requires a value")
			}
			i++
			sep = argv[i]
		case strings.HasPrefix(a, "-"):
			return "", 0, "", false, nil, fmt.Errorf("unknown flag %q", a)
		default:
			positional = append(positional, a)
		}
	}
	return outDir, conc, sep, tree, positional, nil
}

func usage() {
	fmt.Fprintf(os.Stderr, `ltd — download an llms.txt documentation index as markdown files

%s

Usage:
  ltd [flags] <llms.txt-url-or-file> [output-dir]
  ltd [output-dir] <llms.txt-url-or-file> [flags]

The first non-flag argument is the llms.txt URL (or local file); an optional
second non-flag argument is the output directory (same as -o). Flags may
appear before or after the positional arguments.

When two positional arguments are given, the one that looks like a URL (or
an existing file) is treated as the index and the other as the output
directory; otherwise the first is the index.

Examples:
  ltd https://code.claude.com/docs/llms.txt
  ltd https://code.claude.com/docs/llms.txt my-docs
  ltd my-docs https://code.claude.com/docs/llms.txt -j 32
  ltd -tree -o docs https://example.com/llms.txt

Flags:
  -o string    output directory; created when missing, used as-is when it
               exists (default: sanitized first-level heading)
  -j int       number of concurrent downloads (default 16)
  -sep string  separator joining heading parts into flat-mode file names
               (default "  ", two spaces)
  -tree        keep the heading hierarchy as nested directories
               (default: flat)
  -h           show this help
`, repoURL)
}

// looksLikeIndex reports whether s plausibly identifies the llms.txt index:
// an http(s) URL, or a path to an existing file.
func looksLikeIndex(s string) bool {
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		return true
	}
	fi, err := os.Stat(s)
	return err == nil && !fi.IsDir()
}

func main() {
	outDir, conc, sep, tree, positional, err := parseArgs(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "ltd:", err)
		os.Exit(2)
	}
	if len(positional) == 0 || len(positional) > 2 {
		usage()
		os.Exit(2)
	}
	// With two positional args, decide which is the index and which is the
	// output directory: a value that looks like a URL or an existing file is
	// the index; the other is the directory. With one arg it is the index.
	var source, posOut string
	if len(positional) == 1 {
		source = positional[0]
	} else {
		a, b := positional[0], positional[1]
		if looksLikeIndex(a) && !looksLikeIndex(b) {
			source, posOut = a, b
		} else if looksLikeIndex(b) && !looksLikeIndex(a) {
			source, posOut = b, a
		} else {
			// Both or neither look like an index: first is the index,
			// second is the directory.
			source, posOut = a, b
		}
	}

	if conc < 1 {
		conc = 1
	}
	if !tree {
		sepClean, err := sanitizeSeparator(sep)
		if err != nil {
			fmt.Fprintln(os.Stderr, "ltd:", err)
			os.Exit(1)
		}
		sep = sepClean
	}

	// 1. Fetch / read the index.
	ri, err := resolveIndex(source)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ltd:", err)
		os.Exit(1)
	}

	// 2. Parse the heading tree and document links.
	title, root := parseLLMsTXT(ri.data)
	if title == "" {
		title = "docs"
	}
	var links []docLink
	var collect func(*heading)
	collect = func(h *heading) {
		links = append(links, h.links...)
		for _, c := range h.children {
			collect(c)
		}
	}
	collect(root)
	if len(links) == 0 {
		fmt.Fprintln(os.Stderr, "ltd: no document links found in the index")
		os.Exit(1)
	}

	// 3. Decide the output directory: -o wins over the positional argument;
	//    use it when it already exists as a directory, otherwise create it.
	rootDir := strings.TrimSpace(outDir)
	if rootDir == "" {
		rootDir = strings.TrimSpace(posOut)
	}
	if rootDir == "" {
		rootDir = sanitizeSegment(title)
	}
	if fi, err := os.Stat(rootDir); err == nil && fi.IsDir() {
		// existing directory: write into it
	} else if err := os.MkdirAll(rootDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "ltd:", err)
		os.Exit(1)
	}

	// 4. Save the index itself into the output directory.
	indexName := "llms.txt"
	if !ri.isURL {
		indexName = filepath.Base(source)
	}
	if err := os.WriteFile(filepath.Join(rootDir, indexName), ri.data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "ltd:", err)
		os.Exit(1)
	}

	// 5. Plan and download.
	docs := planLayout(links, root, tree, sep)
	// De-duplicate by target path (the same file can be linked twice).
	seen := make(map[string]bool)
	unique := docs[:0]
	for _, d := range docs {
		key := path.Join(append(append([]string{}, d.segments...), d.fileName)...)
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, d)
	}
	docs = unique

	fmt.Printf("index:   %s (%d documents)\n", title, len(docs))
	layoutName := "flat"
	if tree {
		layoutName = "tree"
	}
	fmt.Printf("output:  %s (%s layout)\n", rootDir, layoutName)

	outcomes := downloadAll(docs, rootDir, conc, ri)

	var okCount, reuseCount int
	var failures []string
	for _, o := range outcomes {
		switch {
		case o.err != nil:
			failures = append(failures, o.err.Error())
		case o.reused:
			reuseCount++
		default:
			okCount++
		}
	}
	sort.Strings(failures)
	for _, f := range failures {
		fmt.Fprintln(os.Stderr, "ltd:", f)
	}
	fmt.Printf("done:    %d downloaded, %d up-to-date, %d failed\n", okCount, reuseCount, len(failures))
	if len(failures) > 0 {
		os.Exit(1)
	}
}