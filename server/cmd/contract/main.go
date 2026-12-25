// contract 录制 Java 版的接口响应，或检查某个正在运行的服务是否与录制结果一致。
//
//	go run ./cmd/contract -base http://127.0.0.1:8123 -suite user -record
//	go run ./cmd/contract -base http://127.0.0.1:8123 -suite user
//
// 用例需要写入数据或模拟打印机时，用 -sqlite 指定服务正在使用的数据库文件，并在 127.0.0.1:8883 启动假打印机：
//
//	go run ./cmd/contract -base http://127.0.0.1:8123 -suite device -sqlite /path/hub.db -printers 127.0.0.1:8883 -record
//
// 用例需要拓竹云时，用 -cloud 0.0.0.0:443 启动假拓竹云。Java 版要用 -Djdk.net.hosts.file 把 api.bambulab.cn 指向本机，
// 并用 -Djavax.net.ssl.trustStore 信任 -cert 中的证书。
package main

import (
	"bytes"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"

	"github.com/Marsdlc/mars-printer-hub/server/internal/contract"
	"github.com/Marsdlc/mars-printer-hub/server/internal/fakecloud"
	"github.com/Marsdlc/mars-printer-hub/server/internal/fakeprinter"
)

func main() {
	base := flag.String("base", "http://127.0.0.1:8123", "服务地址")
	suite := flag.String("suite", "", "用例名，对应 testdata/contract/cases/<名称>.json")
	dir := flag.String("dir", "testdata/contract", "对照数据目录")
	record := flag.Bool("record", false, "把响应写入 golden，只能对 Java 版使用")
	sqlite := flag.String("sqlite", "", "服务使用的 SQLite 文件，供 sql 步骤写入数据")
	printers := flag.String("printers", "", "假打印机的监听地址")
	cloud := flag.String("cloud", "", "假拓竹云的监听地址，使用 HTTPS")
	certificate := flag.String("cert", "", "假拓竹云的证书和私钥文件，PEM 格式")
	flag.Parse()
	if err := run(*base, *suite, *dir, *sqlite, *printers, *cloud, *certificate, *record); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(base, suite, dir, sqlite, printers, cloud, certificate string, record bool) error {
	target := contract.Target{BaseURL: base}
	if sqlite != "" {
		db, err := sql.Open("sqlite", "file:"+sqlite+"?mode=rw&_pragma=busy_timeout(5000)")
		if err != nil {
			return err
		}
		defer db.Close()
		target.DB = db
	}
	if printers != "" {
		started, err := fakeprinter.Start(printers)
		if err != nil {
			return err
		}
		defer started.Close()
		target.Printers = started
	}
	if cloud != "" {
		pair, err := tls.LoadX509KeyPair(certificate, certificate)
		if err != nil {
			return err
		}
		started, err := fakecloud.Start(cloud, &pair)
		if err != nil {
			return err
		}
		defer started.Close()
		target.Cloud = started
	}
	steps, err := contract.Load[[]contract.Step](filepath.Join(dir, "cases", suite+".json"))
	if err != nil {
		return err
	}
	goldenPath := filepath.Join(dir, "golden", suite+".json")
	if record {
		actual, err := contract.Run(target, steps, nil)
		if err != nil {
			return err
		}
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
	actual, err := contract.Run(target, steps, golden)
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
