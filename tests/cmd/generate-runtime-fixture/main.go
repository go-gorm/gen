package main

import (
	"flag"
	"path/filepath"

	"gorm.io/gen/tests/internal/runtimefixture"
)

func main() {
	outPath := flag.String("out", "", "generated output directory (default fixture/query, or fixture/querygeneric with -generic)")
	generic := flag.Bool("generic", false, "generate the generic DAO fixture")
	flag.Parse()
	if *outPath == "" {
		name := "query"
		if *generic {
			name = "querygeneric"
		}
		*outPath = filepath.Join("fixture", name)
	}
	if *generic {
		runtimefixture.GenerateGeneric(*outPath)
		return
	}
	runtimefixture.Generate(*outPath)
}
