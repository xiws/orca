package collections

import (
	"testing"
)

type User struct {
	Name string
	Age  int
}
type Score struct {
	Math    int16
	Chinese int16
	English int16
	Total   int16
}

func NewUser(name string, age int) User {
	return User{
		Name: name,
		Age:  age,
	}
}

func NewScorePtr(math, chinese, english, total int16) *Score {
	return &Score{
		Math:    math,
		Chinese: chinese,
		English: english,
		Total:   total,
	}
}

func NewScore(math, chinese, english, total int16) Score {
	return Score{
		Math:    math,
		Chinese: chinese,
		English: english,
		Total:   total,
	}
}

func Print(score Score) {
	_ = score.Total
}

func PrintPtr(score *Score) {
	_ = score.Total
}

func BenchmarkScore_Pointer(b *testing.B) {
	//score := NewScorePtr(24, 69, 77, 100)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		score := int16(i)
		item := NewScorePtr(score, score, score, score)
		PrintPtr(item)
	}
}

func BenchmarkScore(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		score := int16(i)
		item := NewScore(score, score, score, score)
		Print(item)
	}
}

func BenchmarkNew_User(b *testing.B) {
	var name string = "John Doe"
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = NewUser(name, i)
	}
}
