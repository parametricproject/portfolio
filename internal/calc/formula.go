// Package calc implements Portfolio's closed, deterministic formula language.
package calc

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

type Value struct {
	Kind    string  `json:"kind"`
	Number  float64 `json:"number,omitempty"`
	Text    string  `json:"text,omitempty"`
	Boolean bool    `json:"boolean,omitempty"`
}

func Error(s string) Value { return Value{Kind: "error", Text: s} }
func Number(n float64) Value {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return Error("overflow")
	}
	return Value{Kind: "number", Number: n}
}
func Bool(b bool) Value   { return Value{Kind: "boolean", Boolean: b} }
func Text(s string) Value { return Value{Kind: "text", Text: s} }

var Blank = Value{Kind: "blank"}
var numeric = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

func Literal(s string) Value {
	if s == "" {
		return Blank
	}
	if strings.HasPrefix(s, "'") {
		return Text(s[1:])
	}
	if numeric.MatchString(s) {
		n, _ := strconv.ParseFloat(s, 64)
		return Number(n)
	}
	switch strings.ToUpper(s) {
	case "TRUE":
		return Bool(true)
	case "FALSE":
		return Bool(false)
	}
	return Text(s)
}

type Node struct {
	Op, Token  string
	Start, End int
	Args       []*Node
	Value      Value
}
type token struct {
	value      string
	start, end int
}

var lex = regexp.MustCompile(`^(?:[ \t\r\n]+|"(?:[^"]|"")*"|(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?|[$A-Za-z_][$A-Za-z_0-9]*|<>|<=|>=|[-+*/(),:=<>])`)

type parser struct {
	tokens []token
	pos, n int
	issue  string
}

func Parse(input string) (*Node, string) {
	if len(input) > 4096 {
		return nil, "budget"
	}
	if len(input) < 2 || input[0] != '=' {
		return nil, "syntax"
	}
	p := parser{}
	for i := 1; i < len(input); {
		s := lex.FindString(input[i:])
		if s == "" {
			return nil, "syntax"
		}
		if strings.TrimSpace(s) != "" {
			p.tokens = append(p.tokens, token{s, i, i + len(s)})
		}
		i += len(s)
	}
	root := p.expr(1, 1)
	if p.issue != "" {
		return nil, p.issue
	}
	if root == nil || p.pos != len(p.tokens) {
		return nil, "syntax"
	}
	return root, ""
}
func (p *parser) peek() token {
	if p.pos < len(p.tokens) {
		return p.tokens[p.pos]
	}
	return token{}
}
func (p *parser) take(s string) bool {
	if p.peek().value != s {
		return false
	}
	p.pos++
	return true
}

var precedence = map[string]int{"=": 1, "<>": 1, "<": 1, "<=": 1, ">": 1, ">=": 1, "+": 2, "-": 2, "*": 3, "/": 3, ":": 5}

func (p *parser) node(n Node) *Node {
	p.n++
	if p.n > 256 {
		p.issue = "budget"
	}
	return &n
}
func (p *parser) expr(minPrec, depth int) *Node {
	if p.issue != "" {
		return nil
	}
	if depth > 32 {
		p.issue = "budget"
		return nil
	}
	t := p.peek()
	p.pos++
	var left *Node
	switch {
	case t.value == "(":
		left = p.expr(1, depth+1)
		if !p.take(")") {
			p.fail()
		}
	case t.value == "+" || t.value == "-":
		left = p.node(Node{Op: "unary" + t.value, Args: []*Node{p.expr(4, depth+1)}})
	case numeric.MatchString(t.value):
		left = p.node(Node{Op: "literal", Value: Literal(t.value)})
	case strings.HasPrefix(t.value, "\""):
		left = p.node(Node{Op: "literal", Value: Text(strings.ReplaceAll(t.value[1:len(t.value)-1], "\"\"", "\""))})
	case t.value != "" && (t.value[0] == '$' || t.value[0] == '_' || t.value[0] >= 'A' && t.value[0] <= 'Z' || t.value[0] >= 'a' && t.value[0] <= 'z'):
		name := strings.ToUpper(t.value)
		if p.take("(") {
			args := []*Node{}
			if !p.take(")") {
				for {
					args = append(args, p.expr(1, depth+1))
					if p.issue != "" || !p.take(",") {
						break
					}
				}
				if !p.take(")") {
					p.fail()
				}
			}
			left = p.node(Node{Op: "function", Token: name, Args: args})
		} else if name == "TRUE" || name == "FALSE" {
			left = p.node(Node{Op: "literal", Value: Bool(name == "TRUE")})
		} else {
			left = p.node(Node{Op: "ref", Token: name, Start: t.start, End: t.end})
		}
	default:
		p.fail()
		return nil
	}
	for p.issue == "" {
		op := p.peek().value
		prec := precedence[op]
		if prec < minPrec {
			break
		}
		p.pos++
		right := p.expr(prec+1, depth+1)
		left = p.node(Node{Op: op, Args: []*Node{left, right}})
	}
	return left
}
func (p *parser) fail() {
	if p.issue == "" {
		p.issue = "syntax"
	}
}

type Resolver func(*Node) []Value

func Eval(root *Node, resolve Resolver, budget *int) Value {
	var run func(*Node) []Value
	one := func(v Value) []Value { return []Value{v} }
	scalar := func(v []Value) Value {
		if len(v) != 1 {
			return Error("type")
		}
		return v[0]
	}
	run = func(n *Node) []Value {
		*budget--
		if *budget < 0 {
			return one(Error("budget"))
		}
		switch n.Op {
		case "literal":
			return one(n.Value)
		case "ref", ":":
			v := resolve(n)
			*budget -= len(v)
			return v
		case "function":
			if n.Token == "IF" {
				if len(n.Args) != 3 {
					return one(Error("type"))
				}
				test := scalar(run(n.Args[0]))
				if test.Kind == "error" {
					return one(test)
				}
				if test.Kind != "boolean" {
					return one(Error("type"))
				}
				if test.Boolean {
					return run(n.Args[1])
				}
				return run(n.Args[2])
			}
			switch n.Token {
			case "SUM", "MIN", "MAX", "COUNT", "AVERAGE", "AND", "OR", "NOT":
			default:
				return one(Error("name"))
			}
			count := 0
			var acc float64
			truth := n.Token == "AND"
			for _, a := range n.Args {
				for _, v := range run(a) {
					if v.Kind == "error" {
						return one(v)
					}
					switch n.Token {
					case "AND", "OR", "NOT":
						if v.Kind != "boolean" {
							return one(Error("type"))
						}
						if n.Token == "AND" {
							truth = truth && v.Boolean
						} else if n.Token == "OR" {
							truth = truth || v.Boolean
						} else {
							truth = !v.Boolean
						}
						count++
					default:
						if v.Kind != "number" {
							continue
						}
						switch n.Token {
						case "MIN":
							if count == 0 || v.Number < acc {
								acc = v.Number
							}
						case "MAX":
							if count == 0 || v.Number > acc {
								acc = v.Number
							}
						case "COUNT":
						default:
							acc += v.Number
						}
						count++
					}
				}
			}
			switch n.Token {
			case "AND", "OR", "NOT":
				if count == 0 || n.Token == "NOT" && count != 1 {
					return one(Error("type"))
				}
				return one(Bool(truth))
			case "COUNT":
				return one(Number(float64(count)))
			case "SUM":
				return one(Number(acc))
			}
			if count == 0 {
				return one(Error("empty"))
			}
			if n.Token == "AVERAGE" {
				acc /= float64(count)
			}
			return one(Number(acc))
		}
		a := scalar(run(n.Args[0]))
		if a.Kind == "error" {
			return one(a)
		}
		if strings.HasPrefix(n.Op, "unary") {
			if a.Kind != "number" {
				return one(Error("type"))
			}
			if n.Op == "unary-" {
				a.Number = -a.Number
			}
			return one(a)
		}
		b := scalar(run(n.Args[1]))
		if b.Kind == "error" {
			return one(b)
		}
		if a.Kind != b.Kind {
			return one(Error("type"))
		}
		switch n.Op {
		case "+", "-", "*", "/":
			if a.Kind != "number" {
				return one(Error("type"))
			}
			switch n.Op {
			case "+":
				return one(Number(a.Number + b.Number))
			case "-":
				return one(Number(a.Number - b.Number))
			case "*":
				return one(Number(a.Number * b.Number))
			default:
				if b.Number == 0 {
					return one(Error("division_by_zero"))
				}
				return one(Number(a.Number / b.Number))
			}
		}
		cmp := 0
		switch a.Kind {
		case "text":
			cmp = strings.Compare(a.Text, b.Text)
		case "number":
			if a.Number < b.Number {
				cmp = -1
			} else if a.Number > b.Number {
				cmp = 1
			}
		case "boolean":
			if a.Boolean != b.Boolean {
				if a.Boolean {
					cmp = 1
				} else {
					cmp = -1
				}
			}
		}
		switch n.Op {
		case "=":
			return one(Bool(cmp == 0))
		case "<>":
			return one(Bool(cmp != 0))
		case "<":
			return one(Bool(cmp < 0))
		case "<=":
			return one(Bool(cmp <= 0))
		case ">":
			return one(Bool(cmp > 0))
		default:
			return one(Bool(cmp >= 0))
		}
	}
	v := scalar(run(root))
	if *budget < 0 {
		return Error("budget")
	}
	return v
}

var address = regexp.MustCompile(`^(\$?)([A-Z]+)(\$?)([1-9][0-9]*)$`)

func Address(s string) (row, col int, absRow, absCol, ok bool) {
	m := address.FindStringSubmatch(s)
	if m == nil {
		return
	}
	r, err := strconv.Atoi(m[4])
	if err != nil || r > 4096 {
		return
	}
	for _, ch := range m[2] {
		col = col*26 + int(ch-'A') + 1
		if col > 256 {
			return 0, 0, false, false, false
		}
	}
	return r - 1, col - 1, m[3] != "", m[1] != "", true
}
func Label(row, col int, absRow, absCol bool) string {
	s := ""
	for col++; col > 0; col = (col - 1) / 26 {
		s = string(rune('A'+(col-1)%26)) + s
	}
	if absCol {
		s = "$" + s
	}
	if absRow {
		s += "$"
	}
	return s + strconv.Itoa(row+1)
}
