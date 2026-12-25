/*
 * Copyright 2022 ByteDance Inc.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package inst

import (
	"bytes"
	"encoding/binary"
	"testing"

	"golang.org/x/arch/arm64/arm64asm"
)

func TestBuildProxy(t *testing.T) {
	const target, proxy = 0x100000000, 0x140000000
	for _, tc := range []struct {
		name     string
		words    []uint32
		branches []int
		slowPath uintptr
	}{
		{"small frame", []uint32{0xf9400b90, 0xeb3063ff, 0x54000789, 0xf8180ffe, 0xf81f83fd, 0xd10023fd}, []int{8}, 0xf8},
		{"medium frame", []uint32{0xf9400b90, 0xd11003f1, 0xeb10023f, 0x54007189, 0xd11203f4, 0xa93ffa9d}, []int{12}, 0xe3c},
		// Both the subtraction underflow (B.LO) and stack limit (B.LS) take the slow path.
		{"large frame", []uint32{0xf9400b90, 0xd284001b, 0xeb3b63f1, 0x540007a3, 0xeb10023f, 0x54000769}, []int{12, 20}, 0x100},
		{"internal branch", []uint32{0xf9400b90, 0xeb3063ff, 0x54000029, 0xd503201f}, nil, 0},
		{"no stack guard", []uint32{0xd503201f, 0xeb3063ff, 0x54000789}, nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := binary.Write(&buf, binary.LittleEndian, tc.words); err != nil {
				t.Fatal(err)
			}
			code := buf.Bytes()
			original := bytes.Clone(code)
			body := BuildProxy(target, proxy, code)
			if !bytes.Equal(code, original) {
				t.Fatal("modified original code")
			}
			resume := BranchTo(target + uintptr(len(code)))
			if !bytes.HasPrefix(body[len(code):], resume) {
				t.Fatal("wrong fall-through target")
			}
			for _, pos := range tc.branches {
				branch, err := arm64asm.Decode(body[pos:])
				if err != nil {
					t.Fatal(err)
				}
				if branch.Op != arm64asm.B || branch.Enc&15 != tc.words[pos/4]&15 {
					t.Fatalf("changed stack check at %d: %v", pos, branch)
				}
				offset := pos + int(branch.Args[1].(arm64asm.PCRel))
				if offset < len(code)+len(resume) || offset >= len(body) || !bytes.HasPrefix(body[offset:], BranchTo(target+tc.slowPath)) {
					t.Fatalf("branch at +%#x reaches proxy+%#x, want a jump to target+%#x", pos, offset, tc.slowPath)
				}
				copy(original[pos:pos+4], body[pos:pos+4])
			}
			if !bytes.HasPrefix(body, original) {
				t.Fatal("modified unrelated instructions")
			}
		})
	}
}
