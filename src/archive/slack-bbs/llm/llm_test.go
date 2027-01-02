package llm

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"slack-bbs/board"
)

// claude -p に渡す応答の形 (Schema) の欄と、応答を読む型 (board.RespTopic) の欄が一致する
// (片方だけ変えると、LLM の返した欄を黙って読み落とすか、要る欄を返させない)。
func TestSchemaMatchesRespTopic(t *testing.T) {
	var s struct {
		Properties struct {
			Topics struct {
				Items struct {
					Required []string `json:"required"`
				} `json:"items"`
			} `json:"topics"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(Schema), &s); err != nil {
		t.Fatalf("Schema が JSON でない: %v", err)
	}
	var fields []string
	rt := reflect.TypeOf(board.RespTopic{})
	for i := range rt.NumField() {
		fields = append(fields, strings.Split(rt.Field(i).Tag.Get("json"), ",")[0])
	}
	got := slices.Sorted(slices.Values(s.Properties.Topics.Items.Required))
	slices.Sort(fields)
	if !slices.Equal(got, fields) {
		t.Errorf("Schema の required %v と RespTopic の欄 %v が違う", got, fields)
	}
}

// 指示文か応答の形を変えたら、分類のしかたの名前 (キャッシュの使い回しの鍵) も変わる。
func TestClassifierNamesModelAndPrompt(t *testing.T) {
	a, b := Classifier("sonnet"), Classifier("opus")
	if a == b || !strings.HasPrefix(a, "sonnet@") || len(a) <= len("sonnet@") {
		t.Errorf("Classifier: %q %q", a, b)
	}
	if classifierOf("sonnet", "指示 1") == classifierOf("sonnet", "指示 2") {
		t.Errorf("指示文が違っても同じ名前になる")
	}
	if Classifier("sonnet") != classifierOf("sonnet", instructions+Schema) {
		t.Errorf("Classifier が指示文と応答の形の両方からハッシュを取っていない")
	}
}

// structured_output の無い出力 (モデルが断った等) のエラーは、claude が返した本文と subtype を見せる。
func TestParseWithoutStructuredOutputShowsResult(t *testing.T) {
	out := `{"type":"result","subtype":"success","is_error":false,"result":"この依頼には応じられません","usage":{"input_tokens":5,"output_tokens":7}}`
	_, _, err := parse([]byte(out))
	if err == nil {
		t.Fatal("structured_output が無いのにエラーにならない")
	}
	for _, want := range []string{"この依頼には応じられません", `"success"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("エラー %q に %q が無い", err, want)
		}
	}
}

// 使用量は課金の区分 (キャッシュ書き・読み) を分けて持ち、入力の合計にはその両方を含む。
func TestParseSplitsUsageByBillingClass(t *testing.T) {
	out := `{"type":"result","subtype":"success","is_error":false,"result":"","total_cost_usd":0.5,` +
		`"usage":{"input_tokens":10,"cache_creation_input_tokens":200,"cache_read_input_tokens":3000,"output_tokens":40},"structured_output":{"topics":[]}}`
	_, u, err := parse([]byte(out))
	if err != nil {
		t.Fatal(err)
	}
	want := Usage{CostUSD: 0.5, InputTokens: 3210, CacheWriteTokens: 200, CacheReadTokens: 3000, OutputTokens: 40}
	if u != want {
		t.Errorf("Usage = %+v, want %+v", u, want)
	}
}

// 応答の形のテーマの一覧は board.Themes と同じ (片方だけ足すと、知らないテーマとして捨てるか、選べないテーマができる)。
func TestSchemaThemesMatchBoard(t *testing.T) {
	var s struct {
		Properties struct {
			Topics struct {
				Items struct {
					Properties struct {
						Theme struct {
							Enum []string `json:"enum"`
						} `json:"theme"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"topics"`
		} `json:"properties"`
	}
	if err := json.Unmarshal([]byte(Schema), &s); err != nil {
		t.Fatal(err)
	}
	if got := s.Properties.Topics.Items.Properties.Theme.Enum; !slices.Equal(got, board.Themes) {
		t.Errorf("Schema のテーマ %v と board.Themes %v が違う", got, board.Themes)
	}
	for _, th := range board.Themes {
		if !strings.Contains(instructions, th+" (") {
			t.Errorf("指示文にテーマ %s の説明が無い", th)
		}
	}
}
