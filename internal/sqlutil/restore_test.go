package sqlutil

import "testing"

func TestSplitRestoreScriptDelimiter(t *testing.T) {
	script := `CREATE TABLE t (id INT);
DELIMITER ;;
CREATE TRIGGER trg BEFORE INSERT ON t FOR EACH ROW
BEGIN
  SET NEW.id = 1;
  SET NEW.id = 2;
END;;
DELIMITER ;
INSERT INTO t VALUES (3);
`
	stmts := SplitRestoreScript(script, MySQL)
	if len(stmts) != 3 {
		t.Fatalf("got %d statements: %#v", len(stmts), stmts)
	}
	if stmts[0] != "CREATE TABLE t (id INT)" {
		t.Fatalf("stmt0 = %q", stmts[0])
	}
	if !contains(stmts[1], "CREATE TRIGGER trg") || !contains(stmts[1], "SET NEW.id = 2;") {
		t.Fatalf("trigger statement = %q", stmts[1])
	}
	if stmts[2] != "INSERT INTO t VALUES (3)" {
		t.Fatalf("stmt2 = %q", stmts[2])
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
