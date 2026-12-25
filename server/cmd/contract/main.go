// contract 录制 Java 版的接口响应，或检查某个正在运行的服务是否与录制结果一致。
//
//	go run ./cmd/contract -base http://127.0.0.1:8123 -suite user -record
//	go run ./cmd/contract -base http://127.0.0.1:8123 -suite user
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Marsdlc/mars-printer-hub/server/internal/contract"
)

func main() {
	base := flag.String("base", "http://127.0.0.1:8123", "服务地址")
	suite := flag.String("suite", "", "用例名，对应 testdata/contract/cases/<名称>.json")
	dir := flag.String("dir", "testdata/contract", "对照数据目录")
	record := flag.Bool("record", false, "把响应写入 golden，只能对 Java 版使用")
	flag.Parse()
	if err := run(*base, *suite, *dir, *record); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(base, suite, dir string, record bool) error {
	steps, err := contract.Load[[]contract.Step](filepath.Join(dir, "cases", suite+".json"))
	if err != nil {
		return err
	}
	actual, err := contract.Run(base, steps)
	if err != nil {
		return err
	}
	goldenPath := filepath.Join(dir, "golden", suite+".json")
	if record {
		var buffer bytes.Buffer
		encoder := json.NewEncoder(&buffer)
		encoder.SetEscapeHTML(false)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(actual); err != nil {
			return err
		}
		fmt.Printf("已录制 %d 个响应：%s\n", len(actual), goldenPath)
		return os.WriteFile(goldenPath, buffer.Bytes(), 0o644)
	}
	golden, err := contract.Load[[]contract.Result](goldenPath)
	if err != nil {
		return err
	}
	if differences := contract.Diff(steps, golden, actual); len(differences) > 0 {
		for _, difference := range differences {
			fmt.Println(difference)
		}
		return fmt.Errorf("%d 个响应不一致", len(differences))
	}
	fmt.Printf("%d 个响应全部一致\n", len(steps))
	return nil
}
