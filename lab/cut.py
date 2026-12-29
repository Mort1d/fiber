"""Writes the tests of this branch to base/, dropping the ones that build a refusedBody with fields the change renames,
and adding streamedBodyHead, a const the fix defines in request_body.go that the base build does not have."""
s = open("request_body_test.go", encoding="utf-8").read()
a, b = s.index("// slowHalfClose takes as long"), s.index("func Test_App_RequestBody_DropRest")
base = (s[:a] + s[b:]).replace('\t"testing/synctest"\n', "")
base += "\nconst streamedBodyHead = 8 << 10 // the fix defines this in request_body.go; the base build lacks it\n"
open("base/request_body_test.go", "w", encoding="utf-8").write(base)
