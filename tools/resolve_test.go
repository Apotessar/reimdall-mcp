package tools

import "testing"

// TestConstraintNames: quoted constraint and index names go to the catalog lookup, REI3 model
// names (ind_/fk_/pk_/trg_<uuid>) stay with resolveOne.
func TestConstraintNames(t *testing.T) {
	msg := `ERROR: duplicate key value violates unique constraint "query_choice_query_id_name_key" (SQLSTATE 23505); ` +
		`insert or update violates foreign key constraint "fk_d98fa6a4-1111-2222-3333-444455556666"; index "my_own_idx"`
	got := constraintNames(msg)
	if len(got) != 2 || got[0] != "query_choice_query_id_name_key" || got[1] != "my_own_idx" {
		t.Errorf("constraintNames: %v", got)
	}
	if !rei3Schema("app") || !rei3Schema("instance_cluster") || rei3Schema("lsw_tickets") {
		t.Error("rei3Schema")
	}
}
