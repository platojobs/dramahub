package httpserver_test

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// TestOpenAPIPathsMatchRoutes 保证 openapi.yaml 中记录的路径与 gin 实际注册的路由一致。
func TestOpenAPIPathsMatchRoutes(t *testing.T) {
	router := newRouter(t, nil)

	got := make([]string, 0, len(router.Routes()))
	seen := make(map[string]struct{}, len(router.Routes()))
	for _, route := range router.Routes() {
		path := normalizeRoutePath(route.Path)
		if _, ok := seen[path]; ok {
			continue
		}
		seen[path] = struct{}{}
		got = append(got, path)
	}

	docFile := filepath.Join("..", "..", "openapi.yaml")
	want, err := documentedPaths(docFile)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", docFile, err)
	}

	sort.Strings(got)
	sort.Strings(want)

	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("文档路径与路由不一致\n文档: %v\n路由: %v", want, got)
	}
	if len(got) == 0 {
		t.Fatal("未解析到任何路由或文档路径")
	}
}

// normalizeRoutePath 把 gin 的 :param 与 *wildcard 写法转换为 OpenAPI 的 {param} 写法。
func normalizeRoutePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") || strings.HasPrefix(part, "*") {
			parts[i] = "{" + part[1:] + "}"
		}
	}
	return strings.Join(parts, "/")
}

// documentedPaths 读取 openapi.yaml 中 paths 下的一级路径键。
// 这里只解析本项目自有的固定格式，避免为测试引入 YAML 依赖。
func documentedPaths(file string) ([]string, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	paths := make([]string, 0, 8)
	inPaths := false
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), " \t")
		if !inPaths {
			if line == "paths:" {
				inPaths = true
			}
			continue
		}
		if line == "" || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent == 0 {
			break
		}
		if indent != 2 || !strings.HasSuffix(line, ":") {
			continue
		}

		key := strings.TrimSuffix(strings.TrimSpace(line), ":")
		if strings.HasPrefix(key, "/") {
			paths = append(paths, key)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return paths, nil
}
