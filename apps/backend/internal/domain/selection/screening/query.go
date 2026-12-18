package domain

// QueryParams is a transport-independent multi-value query map used by
// domain rules and application ports instead of net/url.Values.
type QueryParams map[string][]string

// Get 按名称获取首个查询参数值。
func (q QueryParams) Get(key string) string {
	if q == nil {
		return ""
	}
	vs := q[key]
	if len(vs) == 0 {
		return ""
	}
	return vs[0]
}

// Set 设置查询参数值。
func (q QueryParams) Set(key, value string) {
	q[key] = []string{value}
}

// Add 追加查询参数值。
func (q QueryParams) Add(key, value string) {
	q[key] = append(q[key], value)
}

// Del 删除指定查询参数。
func (q QueryParams) Del(key string) {
	delete(q, key)
}

// Has 判断查询参数是否存在。
func (q QueryParams) Has(key string) bool {
	if q == nil {
		return false
	}
	_, ok := q[key]
	return ok
}

// Clone 深拷贝查询参数集合。
func (q QueryParams) Clone() QueryParams {
	out := QueryParams{}
	for k, v := range q {
		out[k] = append([]string{}, v...)
	}
	return out
}
