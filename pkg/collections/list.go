package collections

type Number interface {
	~int | ~int32 | ~int64 | ~float32 | ~float64
}

type list[T Number] interface {
	Add(t T)
	Remove(index int)
	Get(int) T
	AddRange(...T) T
}

type List[T any] struct {
	arr []T
}

func NewList[T any](len int) *List[T] {
	return &List[T]{
		arr: make([]T, len),
	}
}

func (l *List[T]) Add(t T) {
	l.arr = append(l.arr, t)
}

func (l *List[T]) Remove(index int) {
	l.arr = append(l.arr[:index], l.arr[index+1:]...)
}

func (l *List[T]) Get(index int) T {
	return l.arr[index]
}

func (l *List[T]) Len() int {
	return len(l.arr)
}

func (l *List[T]) AddRange(ls ...T) {

}
