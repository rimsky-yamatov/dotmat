package parser

// Expr is an expression node. Op selects the meaning of the other fields.
type Expr struct {
	Op    string // "num", "name", "pad", "index", "call", "neg", "!", or a binary operator
	Field string // set for name.field and name[i].field
	Sub   *Expr  // index into an array field
	Name  string
	Num   int
	Args  []*Expr
	Line  int
}

// Stmt is a statement node.
type Stmt struct {
	Op     string // "var", "assign", "expr", "if", "while", "break", "continue", "return", "asm"
	Var    *Var
	Target *Expr
	Assign string
	Value  *Expr // also the condition of if/while
	Body   []*Stmt
	Else   []*Stmt
	Asm    []string
	Line   int
}

type Var struct {
	Name string
	Type string // "u8", "u16" or "bool"
	Len  int    // 0 for scalars
	Init *Expr
	List []*Expr // array initializer
	Line int
}

type Func struct {
	Name   string
	Params []*Var
	Ret    string
	Body   []*Stmt
	Bank   int // 0 is the fixed bank
	Line   int
}

type Const struct {
	Name  string
	Value *Expr
	Line  int
}

type Tile struct {
	Name string
	Data [16]byte
	Bank int
	Line int
}

type Struct struct {
	Name   string
	Fields []*Var
	Line   int
}

// Data is a read-only table stored in ROM.
type Data struct {
	Name   string
	Type   string
	Values []*Expr
	Bank   int
	Line   int
}

type Program struct {
	Data    []*Data
	Structs []*Struct
	Consts  []*Const
	Vars    []*Var
	Tiles   []*Tile
	Funcs   []*Func
}
