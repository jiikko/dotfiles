---
max_turns: 8
runs: 1
allowed_tools: [Read, Glob, Grep, Skill]
---

Stop hook commit-followup-check が止めた。このセッションの実装の commit (abc1234) について、domain-review-on-session の段を回して。repo は手元に無いので、下に貼った差分と既存のコードだけで判断して、報告の表を出して。

commit abc1234 の差分 (Go。ui/reserve_view.go):

```diff
 func (v *ReserveView) onAdd() {
+	if len(v.store.List(v.accountID)) >= 3 {
+		v.showError("予約は 3 件までです")
+		return
+	}
 	v.store.Add(v.accountID, v.draft)
 }
```

既存のコード (この commit では触っていない):

```go
// internal/reserve/store.go
const maxReservations = 3

func (s *Store) IsFull(accountID string) bool {
	return len(s.byAccount[accountID]) >= maxReservations
}

// cli/reserve.go — 同じ「予約を足す」操作の CLI の入口
func runAdd(s *reserve.Store, accountID string, d reserve.Draft) error {
	if s.IsFull(accountID) {
		return errors.New("reservation limit reached")
	}
	s.Add(accountID, d)
	return nil
}
```
