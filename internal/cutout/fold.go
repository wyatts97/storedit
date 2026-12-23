package cutout

import (
	"encoding/binary"
	"errors"
	"strings"
)

// The model was saved with its 20 deformable convolutions written out in a
// hundred small steps each. Those need over 5 GB of memory, and a browser gives
// 4 at most. ONNX has had one step for all of that since version 19, DeformConv,
// which comes to the same numbers with a quarter of the memory. So each group of
// steps is replaced with it here. The weights stay as they are.
//
// An ONNX file is a protocol buffer: fields with a number, one after another,
// some of which hold fields themselves. Only the few that matter are read.

var errModel = errors.New("the model could not be read")

type field struct {
	num   uint64
	n     uint64 // of a number
	val   []byte // of anything else
	whole []byte // with its number and length
}

func fields(b []byte) (l []field, err error) {
	for len(b) > 0 {
		key, k := binary.Uvarint(b)
		if k <= 0 {
			return nil, errModel
		}
		f := field{num: key >> 3}
		end := k
		switch key & 7 {
		case 0:
			n, m := binary.Uvarint(b[k:])
			if m <= 0 {
				return nil, errModel
			}
			f.n, end = n, k+m
		case 1:
			end += 8
		case 2:
			n, m := binary.Uvarint(b[k:])
			if m <= 0 || n > uint64(len(b)-k-m) {
				return nil, errModel
			}
			end = k + m + int(n)
			f.val = b[k+m : end]
		case 5:
			end += 4
		default:
			return nil, errModel
		}
		if end > len(b) {
			return nil, errModel
		}
		f.whole = b[:end]
		l, b = append(l, f), b[end:]
	}
	return l, nil
}

func number(b []byte, num, n uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(b, num<<3), n)
}
func bytesOf[T string | []byte](b []byte, num uint64, v T) []byte {
	return append(binary.AppendUvarint(binary.AppendUvarint(b, num<<3|2), uint64(len(v))), v...)
}

// node is one step of the model.
type node struct {
	in, out  []string
	name, op string
	whole    []byte
	kernel   uint64 // of a convolution
}

func readNode(f field) (node, error) {
	n := node{whole: f.whole}
	l, err := fields(f.val)
	for _, x := range l {
		switch x.num {
		case 1:
			n.in = append(n.in, string(x.val))
		case 2:
			n.out = append(n.out, string(x.val))
		case 3:
			n.name = string(x.val)
		case 4:
			n.op = string(x.val)
		case 5:
			a, err := fields(x.val)
			if err != nil {
				return n, err
			}
			about := ""
			for _, y := range a {
				switch {
				case y.num == 1:
					about = string(y.val)
				case y.num == 8 && about == "kernel_shape" && n.kernel == 0:
					if n.kernel = y.n; y.val != nil { // all of them in one field
						n.kernel, _ = binary.Uvarint(y.val)
					}
				}
			}
		}
	}
	return n, err
}

func attribute(b []byte, name string, kind uint64, v ...uint64) []byte {
	a := bytesOf(nil, 1, name)
	for _, n := range v {
		if kind == 2 {
			a = number(a, 3, n) // one number
		} else {
			a = number(a, 8, n) // several
		}
	}
	return bytesOf(b, 5, number(a, 20, kind))
}

func step(op, name, out string, in []string, more []byte) node {
	var b []byte
	for _, i := range in {
		b = bytesOf(b, 1, i)
	}
	b = bytesOf(bytesOf(bytesOf(b, 2, out), 3, name), 4, op)
	return node{in: in, out: []string{out}, name: name, op: op, whole: bytesOf(nil, 1, append(b, more...))}
}

const half, full = 10, 1 // how ONNX names numbers of 16 and 32 bits

func cast(from, to string, kind uint64) node {
	return step("Cast", to, to, []string{from}, attribute(nil, "to", 2, kind))
}

// fold gives the smaller model in pieces, most of which are pieces of the one it was given.
func fold(model []byte) ([][]byte, error) {
	top, err := fields(model)
	if err != nil {
		return nil, err
	}
	var graph []field
	var head []byte
	for _, f := range top {
		switch f.num {
		case 1: // version of the file format
			head = number(head, 1, 9)
		case 7:
			if graph, err = fields(f.val); err != nil {
				return nil, err
			}
		case 8: // version of the steps
			head = bytesOf(head, 8, number(bytesOf(nil, 1, ""), 2, 19))
		default:
			head = append(head, f.whole...)
		}
	}
	var nodes []node
	var rest [][]byte
	need := map[string]bool{}
	for _, f := range graph {
		switch f.num {
		case 1:
			n, err := readNode(f)
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, n)
		case 13: // sizes of what goes between steps, which are no longer right and can be left out
		case 12:
			l, err := fields(f.val)
			if err != nil {
				return nil, err
			}
			for _, x := range l {
				if x.num == 1 {
					need[string(x.val)] = true
				}
			}
			fallthrough
		default:
			rest = append(rest, f.whole)
		}
	}
	by := map[string]*node{}
	for n := range nodes {
		for _, o := range nodes[n].out {
			by[o] = &nodes[n]
		}
	}
	instead := map[string][]node{}
	for _, n := range nodes {
		at, ok := strings.CutSuffix(n.name, "atrous_conv/Sum")
		if !ok || n.op != "Sum" {
			continue
		}
		at += "atrous_conv/"
		last, pad := by[at+"Conv_output_0"], by[at+"Pad_output_0"]
		if last == nil || pad == nil || len(last.in) < 2 || len(pad.in) < 1 || last.kernel == 0 {
			return nil, errModel
		}
		k, p := last.kernel, last.kernel/2
		in := []string{at + "in", at + "weights", at + "offsets", "", at + "strengths"}
		instead[last.out[0]] = []node{ // it only exists for 32 bits
			cast(pad.in[0], in[0], full), cast(last.in[1], in[1], full), cast(at+"offset_conv/Conv_output_0", in[2], full), cast(at+"Mul_output_0", in[4], full),
			step("DeformConv", at+"DeformConv", at+"wide", in, attribute(attribute(nil, "kernel_shape", 7, k, k), "pads", 7, p, p, p, p)),
			cast(at+"wide", last.out[0], half),
		}
	}
	if len(instead) == 0 {
		return nil, errModel
	}
	var all, keep []node
	for _, n := range nodes {
		if l := instead[strings.Join(n.out, " ")]; l != nil {
			all = append(all, l...)
		} else {
			all = append(all, n)
		}
	}
	// From the end back, steps that nothing asks for any more are left out.
	for i := len(all) - 1; i >= 0; i-- {
		used := false
		for _, o := range all[i].out {
			used = used || need[o]
		}
		if !used {
			continue
		}
		keep = append(keep, all[i])
		for _, x := range all[i].in {
			need[x] = true
		}
	}
	out := [][]byte{head, nil}
	size := 0
	for i := len(keep) - 1; i >= 0; i-- {
		out, size = append(out, keep[i].whole), size+len(keep[i].whole)
	}
	for _, x := range rest {
		out, size = append(out, x), size+len(x)
	}
	out[1] = binary.AppendUvarint(binary.AppendUvarint(nil, 7<<3|2), uint64(size))
	return out, nil
}
