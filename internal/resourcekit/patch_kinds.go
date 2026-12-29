package resourcekit

import "github.com/hashicorp/terraform-plugin-framework/attr"

// What Patched needs of each kind; see valueField.

func (f StringField[M, S]) held(m *M) attr.Value          { return *f.Model(m) }
func (f StringField[M, S]) sent(s *S) (*string, bool)     { return *f.SDK(s), false }
func (f BoolField[M, S]) held(m *M) attr.Value            { return *f.Model(m) }
func (f BoolField[M, S]) sent(s *S) (*bool, bool)         { return *f.SDK(s), false }
func (f BoolValueField[M, S]) held(m *M) attr.Value       { return *f.Model(m) }
func (f BoolValueField[M, S]) sent(s *S) (*bool, bool)    { return f.SDK(s), false }
func (f Float64Field[M, S]) held(m *M) attr.Value         { return *f.Model(m) }
func (f Float64Field[M, S]) sent(s *S) (*float64, bool)   { return *f.SDK(s), false }
func (f DurationField[M, S]) held(m *M) attr.Value        { return *f.Model(m) }
func (f DurationField[M, S]) sent(s *S) (*int64, bool)    { return *f.SDK(s), false }
func (f Int64PtrField[M, S]) held(m *M) attr.Value        { return *f.Model(m) }
func (f Int64PtrField[M, S]) sent(s *S) (*int64, bool)    { return *f.SDK(s), true }
func (f BoolPtrField[M, S]) held(m *M) attr.Value         { return *f.Model(m) }
func (f BoolPtrField[M, S]) sent(s *S) (*bool, bool)      { return *f.SDK(s), true }
func (f DurationPtrField[M, S]) held(m *M) attr.Value     { return *f.Model(m) }
func (f DurationPtrField[M, S]) sent(s *S) (*int64, bool) { return *f.SDK(s), true }

func (f StringLikeField[M, S, T]) held(m *M) attr.Value         { return *f.Model(m) }
func (f StringLikeField[M, S, T]) sent(s *S) (*string, bool)    { return *f.SDK(s), false }
func (f StringLikePtrField[M, S, T]) held(m *M) attr.Value      { return *f.Model(m) }
func (f StringLikePtrField[M, S, T]) sent(s *S) (*string, bool) { return *f.SDK(s), false }

func (f StringListField[M, S]) held(m *M) attr.Value        { return *f.Model(m) }
func (f StringListField[M, S]) sent(s *S) (*[]string, bool) { return present(f.SDK(s)), true }
func (f StringSetField[M, S]) held(m *M) attr.Value         { return *f.Model(m) }
func (f StringSetField[M, S]) sent(s *S) (*[]string, bool)  { return present(f.SDK(s)), true }
func (f Int64ListField[M, S]) held(m *M) attr.Value         { return *f.Model(m) }
func (f Int64ListField[M, S]) sent(s *S) (*[]int64, bool)   { return present(f.SDK(s)), true }
func (f ObjectField[M, S, E]) held(m *M) attr.Value         { return *f.Model(m) }
func (f ObjectField[M, S, E]) sent(s *S) (*E, bool)         { return *f.SDK(s), true }
func (f ObjectListField[M, S, E]) held(m *M) attr.Value     { return *f.Model(m) }
func (f ObjectListField[M, S, E]) sent(s *S) (*[]E, bool)   { return present(f.SDK(s)), true }

// present is a slice member, or nil when the struct leaves it absent.
func present[E any](slice *[]E) *[]E {
	if *slice == nil {
		return nil
	}
	return slice
}
