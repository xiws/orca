package serialize

// Merge 深度合并两个文档表示。
//
// 当 base 与 override 都是 map[string]any 时递归合并同名键；
// 其他情况（标量、切片、类型不同）由 override 整体覆盖 base。
// 返回值不修改 base 或 override。
func Merge(base, override any) any {
	baseMap, baseOK := base.(map[string]any)
	overrideMap, overrideOK := override.(map[string]any)
	if !baseOK || !overrideOK {
		return override
	}
	out := make(map[string]any, len(baseMap)+len(overrideMap))
	for k, v := range baseMap {
		out[k] = v
	}
	for k, v := range overrideMap {
		if prev, ok := out[k]; ok {
			out[k] = Merge(prev, v)
		} else {
			out[k] = v
		}
	}
	return out
}
