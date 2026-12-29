// Command goclient uploads with net/http: goclient base path MiB repeats [chunked].
package main

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strconv"
	"time"
)

func main() {
	base, path := os.Args[1], os.Args[2]
	mb, _ := strconv.ParseFloat(os.Args[3], 64)
	n, _ := strconv.Atoi(os.Args[4])
	got := map[string]int{}
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	f, _ := w.CreateFormFile("file", "big.bin")
	f.Write(bytes.Repeat([]byte("x"), int(mb*(1<<20))))
	w.Close()
	c := http.Client{Transport: &http.Transport{}, Timeout: 40 * time.Second}
	answer := func(r *http.Response, err error) string {
		if err != nil {
			return "ERROR"
		}
		defer r.Body.Close()
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return "ERROR in the body"
		}
		return strconv.Itoa(r.StatusCode) + " " + string(body)
	}
	for range n {
		var body io.Reader = bytes.NewReader(b.Bytes())
		if len(os.Args) > 5 {
			body = io.MultiReader(body) // of a length net/http does not know
		}
		k := answer(c.Post(base+path, w.FormDataContentType(), body))
		k += " +" + answer(c.Get(base+"/next"))
		got[k]++
	}
	json.NewEncoder(os.Stdout).Encode(got)
}
