//go:build geo_embedded_data && !geo_word_prefix

package main

import _ "embed"

const defaultListen = "127.0.0.1:8081"

//go:embed catalog.snapshot
var snapshot string
