# ltd

[![Go](https://img.shields.io/badge/go-1.24+-00ADD8?logo=go&logoColor=white)](https://go.dev)

[English](#english) | [中文](#中文)

---

<a name="english"></a>

## English

Download an [llms.txt](https://llmstxt.org/) documentation index and save all referenced markdown files in a clean directory layout derived from the document headings.

Point it at any `llms.txt` URL (or a local file) and `ltd` will:

1. Read the index and extract the first `#` heading as the project title
2. Create an output directory named after that title (or use the one you specify)
3. Save the source `llms.txt` into the output directory
4. Download every linked `.md` document in parallel

### Install

```bash
go install github.com/ejfkdev/ltd@latest
```

Or build from source:

```bash
git clone https://github.com/ejfkdev/ltd
cd ltd
go build -o ltd .
```

### Usage

```bash
# Default: flat layout, 16 concurrent downloads, directory named after the H1 title
ltd https://code.claude.com/docs/llms.txt

# Output directory as a positional argument (after or before the URL)
ltd https://code.claude.com/docs/llms.txt my-docs
ltd my-docs https://code.claude.com/docs/llms.txt

# Flags may appear anywhere — before, between, or after positional args
ltd https://code.claude.com/docs/llms.txt my-docs -j 32 -tree

# Keep the heading hierarchy as nested directories
ltd -tree https://code.claude.com/docs/llms.txt

# Custom separator for flat-mode file names
ltd -sep " — " https://code.claude.com/docs/llms.txt

# Read from a local file instead of a URL
ltd ./llms.txt
```

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `-o` | *(H1 title)* | Output directory. Created if missing; used as-is if it already exists. |
| `-j` | `16` | Number of concurrent downloads. |
| `-sep` | `"  "` (two spaces) | Separator joining heading parts into flat-mode file names. |
| `-tree` | `false` | Keep the heading hierarchy as nested directories instead of flat. |
| `-h` | — | Show help. |

#### Positional arguments

The first non-flag argument is the llms.txt URL (or local file). An optional
second non-flag argument is the output directory — equivalent to `-o`, which
wins when both are given. When two positional arguments are provided, the one
that looks like a URL (or an existing file) is treated as the index and the
other as the directory; otherwise the first is the index.

### Output Layouts

#### Flat (default)

All documents land in a single directory. File names join the heading chain and the document title with the separator:

```
Claude Code Docs/
├── llms.txt
├── Getting started  Overview  Getting started  Overview.md
├── Getting started  Overview  Getting started  Quickstart.md
├── Administration  Setup and access  Deployment  Enterprise deployment overview.md
└── ...
```

#### Tree (`-tree`)

Documents are placed in nested directories mirroring the heading structure. A directory is only created when a document lives directly inside it:

```
Claude Code Docs/
├── llms.txt
├── Getting started/
│   └── Overview/
│       └── Getting started/
│           ├── Overview.md
│           ├── Quickstart.md
│           └── Claude Code changelog.md
├── Administration/
│   └── Setup and access/
│       └── Deployment/
│           └── Enterprise deployment overview.md
└── ...
```

### Path Sanitization

Every heading and file name is sanitized to be a legal path on **Windows, Linux, and macOS**:

- `< > : " / \ | ? *` are replaced with `_`
- Control characters and zero-width spaces are stripped
- Trailing dots and spaces are trimmed (Windows rule)
- Reserved device names (`CON`, `PRN`, `NUL`, `COM1`–`COM9`, `LPT1`–`LPT9`) are prefixed with `_`
- `<details><summary>Title</summary></details>` patterns are decoded to `Title`
- Names are truncated to 120 bytes

### Features

- **Parallel downloads** — configurable concurrency (default 16)
- **Incremental** — already-downloaded files are skipped on re-run
- **Relative links** — resolved against the index file's directory for local indexes
- **Deduplication** — the same URL linked from multiple headings is downloaded once
- **Local files** — works with a local `llms.txt` as well as a URL
- **Exit codes** — `0` on success, `1` on any download failure, `2` on usage error

### Example

```bash
$ ltd https://code.claude.com/docs/llms.txt
index:   Claude Code Docs (234 documents)
output:  Claude Code Docs (flat layout)
done:    234 downloaded, 0 up-to-date, 0 failed
```

---

<a name="中文"></a>

## 中文

下载 [llms.txt](https://llmstxt.org/) 文档索引，并把其中引用的所有 markdown 文件按照文档标题层级保存为整洁的目录结构。

传入任意 `llms.txt` 的 URL（或本地文件），`ltd` 会：

1. 读取索引，提取第一个 `#` 标题作为项目标题
2. 以该标题创建输出目录（或使用你指定的目录）
3. 将源 `llms.txt` 保存到输出目录中
4. 并行下载所有链接的 `.md` 文档

### 安装

```bash
go install github.com/ejfkdev/ltd@latest
```

或从源码构建：

```bash
git clone https://github.com/ejfkdev/ltd
cd ltd
go build -o ltd .
```

### 用法

```bash
# 默认：平铺布局，16 并发下载，目录名取自 H1 标题
ltd https://code.claude.com/docs/llms.txt

# 用位置参数指定输出目录（URL 前后均可）
ltd https://code.claude.com/docs/llms.txt my-docs
ltd my-docs https://code.claude.com/docs/llms.txt

# flag 可以出现在任意位置——位置参数之前、之间或之后
ltd https://code.claude.com/docs/llms.txt my-docs -j 32 -tree

# 保持标题层级为嵌套目录
ltd -tree https://code.claude.com/docs/llms.txt

# 自定义平铺模式文件名的分隔符
ltd -sep " — " https://code.claude.com/docs/llms.txt

# 读取本地文件而非 URL
ltd ./llms.txt
```

### 参数说明

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `-o` | *（H1 标题）* | 输出目录。不存在则创建；已存在则直接使用。 |
| `-j` | `16` | 并发下载数。 |
| `-sep` | `"  "`（两个空格） | 平铺模式下拼接标题各部分的分隔符。 |
| `-tree` | `false` | 保持标题层级为嵌套目录，而非平铺。 |
| `-h` | — | 显示帮助。 |

#### 位置参数

第一个非 flag 参数是 llms.txt 的 URL（或本地文件）。可选的第二个非 flag
参数是输出目录——等价于 `-o`，两者同时给出时 `-o` 优先。当给出两个位置
参数时，看起来像 URL（或已存在的文件）的那个被视为索引，另一个被视为目录；
无法判断时第一个作为索引。

### 输出布局

#### 平铺（默认）

所有文档放在同一个目录下。文件名由标题链和文档标题用分隔符拼接而成：

```
Claude Code Docs/
├── llms.txt
├── Getting started  Overview  Getting started  Overview.md
├── Getting started  Overview  Getting started  Quickstart.md
├── Administration  Setup and access  Deployment  Enterprise deployment overview.md
└── ...
```

#### 树形（`-tree`）

文档按照标题层级放入嵌套目录。只有当某一级标题下直接存放了文档时，才会创建对应目录：

```
Claude Code Docs/
├── llms.txt
├── Getting started/
│   └── Overview/
│       └── Getting started/
│           ├── Overview.md
│           ├── Quickstart.md
│           └── Claude Code changelog.md
├── Administration/
│   └── Setup and access/
│       └── Deployment/
│           └── Enterprise deployment overview.md
└── ...
```

### 路径净化

所有标题和文件名都会被净化，确保在 **Windows、Linux 和 macOS** 上都是合法路径：

- `< > : " / \ | ? *` 替换为 `_`
- 去除控制字符和零宽字符
- 修剪末尾的点和空格（Windows 规则）
- 保留设备名（`CON`、`PRN`、`NUL`、`COM1`–`COM9`、`LPT1`–`LPT9`）前加 `_`
- `<details><summary>Title</summary></details>` 模式解码为 `Title`
- 名称截断到 120 字节

### 特性

- **并行下载** — 并发数可配置（默认 16）
- **增量下载** — 重复运行时跳过已下载的文件
- **相对链接** — 本地索引的相对链接相对于索引文件所在目录解析
- **去重** — 同一 URL 被多个标题链接时只下载一次
- **本地文件** — 既支持 URL 也支持本地 `llms.txt`
- **退出码** — 成功为 `0`，有下载失败为 `1`，用法错误为 `2`

### 示例

```bash
$ ltd https://code.claude.com/docs/llms.txt
index:   Claude Code Docs (234 documents)
output:  Claude Code Docs (flat layout)
done:    234 downloaded, 0 up-to-date, 0 failed
```

---

## License / 许可

MIT