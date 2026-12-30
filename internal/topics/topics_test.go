package topics

import (
	"reflect"
	"testing"
)

// @relation(R-FIND-2, scope=line)
func TestAnswerIsChecked(t *testing.T) {
	const answer = `{"type":"result","structured_output":{"topics":[{"name":"A","turns":[1,2,99,-1]},{"name":"B","turns":[2,3]},{"name":"C","turns":[0]}]}}`
	want := []Topic{{"A", []int{1, 2}}, {"B", []int{3}}}
	for _, data := range []string{answer, `[{"type":"system"},` + answer + `]`} {
		got, err := parse([]byte(data), 4)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%v %v", got, err)
		}
	}
	if _, err := parse([]byte(`{"type":"result","is_error":true,"result":"no login"}`), 4); err == nil {
		t.Error("an error of claude was accepted")
	}
}
