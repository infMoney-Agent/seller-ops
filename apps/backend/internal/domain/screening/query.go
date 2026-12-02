package domain

// QueryParams is a transport-independent multi-value query map used by
// domain rules and application ports instead of net/url.Values.
type QueryParams map[string][]string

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

func (q QueryParams) Set(key, value string) {
	q[key] = []string{value}
}

func (q QueryParams) Add(key, value string) {
	q[key] = append(q[key], value)
}

func (q QueryParams) Del(key string) {
	delete(q, key)
}

func (q QueryParams) Has(key string) bool {
	if q == nil {
		return false
	}
	_, ok := q[key]
	return ok
}

func (q QueryParams) Clone() QueryParams {
	out := QueryParams{}
	for k, v := range q {
		out[k] = append([]string{}, v...)
	}
	return out
}
