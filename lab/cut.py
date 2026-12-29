"""Writes the tests of this branch to base/, but for the one that builds a refusedBody, whose fields the change renames."""
s = open("request_body_test.go", encoding="utf-8").read()
a, b = s.index("// slowHalfClose takes as long"), s.index("func Test_App_RequestBody_DropRest")
open("base/request_body_test.go", "w", encoding="utf-8").write((s[:a] + s[b:]).replace('\t"testing/synctest"\n', ""))
