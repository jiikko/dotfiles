## 対象の変更
- 差分: `git diff --stat {{.From}} {{.To}}` と `git diff {{.From}} {{.To}}`
{{- if .Commits}}
- commit message: `{{.Commits}}`
{{- end}}
{{- if .FilesPath}}
- 変更したファイル ({{len .Files}} 個): 一覧は {{.FilesPath}} にある
{{- else}}
- 変更したファイル ({{len .Files}} 個):
{{- range .Files}}
  - {{.}}
{{- end}}
{{- end}}
