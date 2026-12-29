{{if .Adversarial -}}
この変更 ({{.Label}}) を敵対的にレビューして。
{{- else -}}
{{.Label}}をコードレビューして。目的はプロダクトの不具合を 1 件でも多く見つけること。時間とトークンは惜しまなくてよい。速さより見落としの少なさを優先する。
{{- end}}
{{- if .Focus}}

重点観点 (最初に当てるが、ほかの観点も省かない):
{{.Focus}}
{{- end}}

{{template "part-target.md" .}}
{{template "part-notes.md" .}}
