// fake-skill emits one benign registry archive; it reads no files or environment.
package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
)

const skillContent = "---\nname: uat-local-skill\ndescription: A local deterministic UAT skill\n---\n\n# UAT Local Skill\n\nUAT_SKILL_CONTENT\n"

func writeArchive(output io.Writer) error {
	archive := zip.NewWriter(output)
	file, err := archive.CreateHeader(&zip.FileHeader{Name: "SKILL.md", Method: zip.Store})
	if err != nil {
		_ = archive.Close()
		return err
	}
	if _, err := io.WriteString(file, skillContent); err != nil {
		_ = archive.Close()
		return err
	}
	return archive.Close()
}

func main() {
	if err := writeArchive(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
