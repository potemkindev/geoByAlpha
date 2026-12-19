//go:build geo_word_prefix

package main

import _ "embed"

const defaultListen = "127.0.0.1:8082"

//go:embed words.snapshot
var snapshot string
