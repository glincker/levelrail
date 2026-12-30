package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const postmanSchema = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

type collectionFile struct {
	Info     collectionInfo   `json:"info"`
	Item     []collectionItem `json:"item"`
	Variable []collectionPair `json:"variable"`
}

type collectionInfo struct {
	Name   string `json:"name"`
	Schema string `json:"schema"`
}

type collectionPair struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type collectionItem struct {
	Name    string            `json:"name"`
	Request collectionRequest `json:"request"`
}

type collectionRequest struct {
	Method string           `json:"method"`
	Header []collectionPair `json:"header"`
	URL    collectionURL    `json:"url"`
	Body   *collectionBody  `json:"body,omitempty"`
}

type collectionURL struct {
	Raw      string           `json:"raw"`
	Host     []string         `json:"host"`
	Path     []string         `json:"path"`
	Query    []collectionPair `json:"query,omitempty"`
	Variable []collectionPair `json:"variable,omitempty"`
}

type collectionBody struct {
	Mode string `json:"mode"`
	Raw  string `json:"raw"`
}

// buildCollection writes names only: every value is left empty for the reader.
func buildCollection(app, baseURL string, ops []apiclient.APIOperation) collectionFile {
	// ref: e5feeec8ea2e
	out := collectionFile{
		Info:     collectionInfo{Name: app, Schema: postmanSchema},
		Item:     []collectionItem{},
		Variable: []collectionPair{{Key: "baseUrl", Value: baseURL}},
	}
	for _, op := range ops {
		req := collectionRequest{Method: strings.ToUpper(op.Method), Header: []collectionPair{},
			URL: collectionURL{Host: []string{"{{baseUrl}}"}, Path: []string{}}}
		for _, seg := range strings.Split(strings.Trim(op.Path, "/"), "/") {
			if name, ok := strings.CutPrefix(seg, "{"); ok && strings.HasSuffix(name, "}") {
				name = strings.TrimSuffix(name, "}")
				seg = ":" + name
				req.URL.Variable = append(req.URL.Variable, collectionPair{Key: name})
			}
			req.URL.Path = append(req.URL.Path, seg)
		}
		body := map[string]string{}
		hasBody := false
		var query []string
		for _, r := range op.Required {
			kind, name, _ := strings.Cut(r, ":")
			switch kind {
			case "query":
				req.URL.Query = append(req.URL.Query, collectionPair{Key: name})
				query = append(query, name+"=")
			case "header":
				req.Header = append(req.Header, collectionPair{Key: name})
			case "body":
				hasBody = true
				if name != "" {
					body[name] = ""
				}
			}
		}
		req.URL.Raw = "{{baseUrl}}/" + strings.Join(req.URL.Path, "/")
		if len(query) > 0 {
			req.URL.Raw += "?" + strings.Join(query, "&")
		}
		if hasBody {
			raw, err := json.MarshalIndent(body, "", "  ")
			if err == nil {
				req.Header = append(req.Header, collectionPair{Key: "Content-Type", Value: "application/json"})
				req.Body = &collectionBody{Mode: "raw", Raw: string(raw)}
			}
		}
		out.Item = append(out.Item, collectionItem{Name: req.Method + " " + op.Path, Request: req})
	}
	return out
}

func runAppsAPICollection(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	label := "apps api-collection"
	var deploy, out, baseURL string
	usage := fmt.Sprintf(`Usage:
  %[1]s apps api-collection <name> [--deploy ID] [--base-url URL] [--out FILE] [flags]

Writes the app's own API as a Postman collection (v2.1), which common API
clients open. Built from the document stored after a deploy ("apps api-changes
<name> --capture" reads it now). It holds no token and no example values; set
the baseUrl variable and add credentials in your client.
%[2]s`, prog, commonFlagsHelp)
	c, code, ok := parseCLICall(prog, label, usage, args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&deploy, "deploy", "", "deploy id (default: the newest deploy with a document)")
		fs.StringVar(&baseURL, "base-url", "http://localhost:8080", "value of the baseUrl variable")
		fs.StringVar(&out, "out", "", "write to this new file (default stdout)")
	})
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	app := c.fs.Arg(0)
	doc, err := c.client.APIDocument(context.Background(), app, deploy)
	if err != nil {
		return c.fail(fmt.Errorf("read the API document of app %q: %w", app, err))
	}
	data, err := json.MarshalIndent(buildCollection(app, baseURL, doc.Operations), "", "  ")
	if err != nil {
		return c.fail(fmt.Errorf("encode collection: %w", err))
	}
	data = append(data, '\n')
	if doc.Truncated {
		_, _ = fmt.Fprintln(stderr, "note: the stored document was cut off, some operations are missing")
	}
	if out == "" {
		_, _ = stdout.Write(escapeC1(data))
		return exitOK
	}
	if err := writeNewFile(out, data, 0o600); err != nil {
		return c.fail(err)
	}
	_, _ = fmt.Fprintf(stdout, "wrote %s (%d requests)\n", out, len(doc.Operations))
	return exitOK
}
