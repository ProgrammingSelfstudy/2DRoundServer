package store

import "testing"

func TestPartnerSwapAndConvertPreserveTalentsAndWearables(t *testing.T) {
	s := open(t)
	if err := s.EnsureServer(srv("symlf_1")); err != nil {
		t.Fatal(err)
	}
	acc, err := s.CreateAccount(PlatformH5, "swaptest", "hash", "")
	if err != nil {
		t.Fatal(err)
	}
	role, err := s.CreateRole(acc.ID, "symlf_1", "置换验证", 0, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	src, err := s.GrantEmpowered(role.RID, 10501, 6, 100, 5, []Talent{{Pos: 1, SkillID: 700101}}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPartnerLocked(role.RID, src.PartnerID, false); err != nil {
		t.Fatal(err)
	}
	fodder, err := s.GrantEmpowered(role.RID, 10502, 5, 1, 0, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPartnerLocked(role.RID, fodder.PartnerID, false); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveArtifacts(role.RID, &ArtifactDoc{
		Pieces: []ArtPiece{
			{ID: 104510001, Base: 10451, Star: 1, Partner: src.PartnerID, Pos: 1},
			{ID: 104520001, Base: 10452, Star: 1, Partner: fodder.PartnerID, Pos: 1},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveHoly(role.RID, &HolyDoc{
		Pieces: []HolyPiece{
			{ID: 1, Base: 51001, Partner: src.PartnerID, Slot: 1},
			{ID: 2, Base: 51002, Partner: fodder.PartnerID, Slot: 1},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveHorcrux(role.RID, &HorcruxDoc{
		Heroes: map[int64]HorcruxState{
			src.PartnerID:    {Status: 1, Lev: 5},
			fodder.PartnerID: {Status: 1, Lev: 2},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.StartPartnerChange(role.RID, src.PartnerID, 10503, nil, nil); err != nil {
		t.Fatal(err)
	}
	swapped, err := s.SavePartnerChange(role.RID, src.PartnerID)
	if err != nil {
		t.Fatal(err)
	}
	if len(swapped.Talents) != 1 || swapped.Talents[0].SkillID != 700101 || len(swapped.Artifacts) != 1 || len(swapped.Holy) != 1 || swapped.Horcrux.Lev != 5 {
		t.Fatalf("SavePartnerChange dropped state: %+v", swapped)
	}

	converted, err := s.ConvertPartner(role.RID, swapped.PartnerID, 10504, []int64{fodder.PartnerID}, nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(converted.Talents) != 1 || len(converted.Artifacts) != 1 || len(converted.Holy) != 1 || converted.Horcrux.Lev != 5 {
		t.Fatalf("ConvertPartner dropped target state: %+v", converted)
	}
	have, err := s.RoleItems(role.RID)
	if err != nil {
		t.Fatal(err)
	}
	if have[10452] != 1 || have[51002] != 1 {
		t.Fatalf("consumed fodder wearables were not refunded: %v", have)
	}
}
