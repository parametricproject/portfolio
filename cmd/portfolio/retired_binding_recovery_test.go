package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"portfolio/internal/calc"
	"portfolio/internal/core"
	"portfolio/internal/storage"
)

func TestRetiredCalculationBindingRecovery(t *testing.T) {
	for _, retireKind := range []string{"attribute", "entity"} {
		t.Run(retireKind, func(t *testing.T) {
			ctx := context.Background()
			home := t.TempDir()
			store, owner, err := storage.Open(ctx, home)
			requireRecoveryResult(t, "open source installation", err)
			t.Cleanup(func() { requireRecoveryResult(t, "close source installation", store.Close()) })
			menu := core.NewMenu(owner, store)

			source := func(command core.SourceCommand) core.NativeSource {
				t.Helper()
				items, err := menu.ChangeSource(ctx, command)
				requireRecoveryResult(t, "create "+command.Action, err)
				for _, item := range items {
					if item.Kind == command.Action && item.Name == command.Name {
						return item
					}
				}
				t.Fatalf("created %s %q was absent", command.Action, command.Name)
				return core.NativeSource{}
			}
			bindingFor := func() (core.NativeSource, core.NativeSource, core.Binding) {
				t.Helper()
				domain := source(core.SourceCommand{Action: "domain", Name: "Measurements"})
				entity := source(core.SourceCommand{Action: "entity", Name: "Sample", Domain: domain.ID})
				value := "4"
				attr := source(core.SourceCommand{Action: "attribute", ParentID: entity.ID, Name: "Weight", ValueType: "decimal", Value: &value})
				return entity, attr, core.Binding{Kind: "entity", EntityID: entity.ID, AttributeID: attr.ID}
			}
			foreign, err := menu.Create(ctx, "Foreign profile")
			requireRecoveryResult(t, "create foreign profile", err)
			_, err = menu.Switch(ctx, foreign.ID)
			requireRecoveryResult(t, "switch to foreign profile", err)
			_, _, foreignBinding := bindingFor()
			_, err = menu.Switch(ctx, owner)
			requireRecoveryResult(t, "switch to source profile", err)
			entity, attr, binding := bindingFor()
			otherEntity := source(core.SourceCommand{Action: "entity", Name: "Other sample", Domain: entity.Domain})

			project, err := menu.CreateProject(ctx, "Retained sources")
			requireRecoveryResult(t, "create Project", err)
			scope := activeRecoveryScope(t, ctx, menu)
			receipt, err := menu.CreateFocus(ctx, scope, core.FocusCreation{
				InitialType: core.SheetType, TableDimensions: core.TableDimensions{RowCount: 1, ColumnCount: 1},
				Revision: 1, RequestID: "69ae1976-4a6a-478f-a189-a03667d35236",
			})
			requireRecoveryResult(t, "create Spreadsheet Focus", err)
			detail, err := menu.FocusDetail(ctx, scope, receipt.FocusID)
			requireRecoveryResult(t, "read Spreadsheet Focus", err)
			detail, err = menu.ChangeElements(ctx, scope, core.ElementChange{
				Action: "create", Type: core.ChartType, FocusID: receipt.FocusID, Revision: detail.Focus.Revision,
				Rect: core.Rect{Width: 240, Height: 160},
			})
			requireRecoveryResult(t, "create Chart", err)
			sheet, chart := detail.Elements[0], detail.Elements[1]
			row, column := sheet.Sheet.Rows[0].ID, sheet.Sheet.Columns[0].ID

			writeSheet := func(b core.Binding) error {
				_, err := menu.Computation(ctx, scope, "sheet", core.CalcRequest{
					FocusID: receipt.FocusID, ElementID: sheet.ID, ContentRevision: sheet.ContentRevision,
					Patch: &core.SheetPatch{Cells: []core.CellInput{{
						RowID: row, ColumnID: column, Input: "=RATE", Sources: map[string]core.Binding{"RATE": b},
					}}},
				})
				return err
			}
			writeChart := func(b core.Binding) error {
				_, err := menu.Computation(ctx, scope, "chart", core.CalcRequest{
					FocusID: receipt.FocusID, ElementID: chart.ID, ContentRevision: chart.ContentRevision,
					Chart: &core.Chart{Type: "line", Series: []core.ChartSeries{{Label: "Weight", Entities: []core.Binding{b}}}},
				})
				return err
			}
			wrongOwner := binding
			wrongOwner.EntityID = otherEntity.ID
			for _, invalid := range []core.Binding{foreignBinding, wrongOwner} {
				if err := writeSheet(invalid); !errors.Is(err, core.ErrFocus) {
					t.Fatalf("Spreadsheet write for binding %+v returned %v, want invalid Focus", invalid, err)
				}
				if err := writeChart(invalid); !errors.Is(err, core.ErrFocus) {
					t.Fatalf("Chart write for binding %+v returned %v, want invalid Focus", invalid, err)
				}
			}
			requireRecoveryResult(t, "bind Spreadsheet", writeSheet(binding))
			requireRecoveryResult(t, "bind Chart", writeChart(binding))
			_, err = menu.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false)
			requireRecoveryResult(t, "return after authoring", err)

			verify := func(t *testing.T, active *core.Menu, missing bool) {
				t.Helper()
				profile, err := active.Profile(ctx)
				requireRecoveryResult(t, "read active profile", err)
				if profile.ID != owner {
					t.Fatalf("profile ID = %q, want %q", profile.ID, owner)
				}
				snapshot, err := active.Projects(ctx)
				requireRecoveryResult(t, "read Project catalog", err)
				for _, item := range snapshot.Projects {
					if item.ID == project.ID {
						_, err = active.LaunchProject(ctx, item.ID, item.Revision, snapshot.Environment.Revision)
						requireRecoveryResult(t, "launch restored Project", err)
						break
					}
				}
				current := activeRecoveryScope(t, ctx, active)
				got, err := active.Computation(ctx, current, "sheet-page", core.CalcRequest{
					FocusID: receipt.FocusID, ElementID: sheet.ID, Rows: 1, Columns: 1,
				})
				requireRecoveryResult(t, "read Spreadsheet", err)
				cells := got.(core.Page).Cells
				expectedValue, expectedStatus := calc.Number(4), "available"
				if missing {
					expectedValue, expectedStatus = calc.Error("missing"), "missing"
				}
				if len(cells) != 1 || cells[0].RowID != row || cells[0].ColumnID != column ||
					cells[0].Input != "=RATE" || cells[0].Sources["RATE"] != binding || cells[0].Value != expectedValue {
					t.Fatalf("Spreadsheet cells = %+v, want original addresses and binding with %+v", cells, expectedValue)
				}
				got, err = active.Computation(ctx, current, "chart-projection", core.CalcRequest{
					FocusID: receipt.FocusID, ElementID: chart.ID,
				})
				requireRecoveryResult(t, "read Chart projection", err)
				series := got.(core.Projection).Series
				if len(series) != 1 || len(series[0].Points) != 1 {
					t.Fatalf("expected one retained Chart point: %+v", series)
				}
				point := series[0].Points[0]
				if point.Status != expectedStatus || (missing && point.Y != nil) ||
					(!missing && (point.Y == nil || *point.Y != 4)) {
					t.Fatalf("Chart point = %+v, want %s", point, expectedStatus)
				}
				detail, err := active.FocusDetail(ctx, current, receipt.FocusID)
				requireRecoveryResult(t, "read retained Chart definition", err)
				for _, element := range detail.Elements {
					if element.ID == chart.ID && element.Chart != nil && len(element.Chart.Series) == 1 {
						refs := element.Chart.Series[0].Entities
						if len(refs) == 1 && refs[0] == binding {
							_, err = active.ReturnFromProject(ctx, project.ID, current.EnvironmentRevision, false)
							requireRecoveryResult(t, "return after verification", err)
							return
						}
					}
				}
				t.Fatalf("Chart %q did not retain binding %+v", chart.ID, binding)
			}
			verify(t, menu, false)
			var liveBackup bytes.Buffer
			requireRecoveryResult(t, "export live generation", menu.ExportProfile(ctx, &liveBackup))

			target := attr
			if retireKind == "entity" {
				target = entity
			}
			_, err = menu.ChangeSource(ctx, core.SourceCommand{
				Action: "delete", ID: target.ID, Revision: target.Revision, Confirm: true,
			})
			requireRecoveryResult(t, "retire "+retireKind, err)
			verify(t, menu, true)

			t.Run("export_inspect_fresh_restore", func(t *testing.T) {
				var retiredBackup bytes.Buffer
				requireRecoveryResult(t, "export retired generation", menu.ExportProfile(ctx, &retiredBackup))
				fresh, freshOwner, err := storage.Open(ctx, t.TempDir())
				requireRecoveryResult(t, "open fresh installation", err)
				t.Cleanup(func() { requireRecoveryResult(t, "close fresh installation", fresh.Close()) })
				destination := core.NewMenu(freshOwner, fresh)
				preview, err := destination.InspectProfile(ctx, bytes.NewReader(retiredBackup.Bytes()))
				requireRecoveryResult(t, "inspect retired backup", err)
				if preview.Installed || preview.ProfileID != owner {
					t.Fatalf("expected uninstalled profile %q, got %+v", owner, preview)
				}
				requireRecoveryResult(t, "restore retired backup", destination.RestoreProfile(ctx, preview.Ticket, ""))
				_, err = destination.Switch(ctx, owner)
				requireRecoveryResult(t, "switch to restored profile", err)
				verify(t, destination, true)
			})

			t.Run("replace_and_rollback", func(t *testing.T) {
				preview, err := menu.InspectProfile(ctx, bytes.NewReader(liveBackup.Bytes()))
				requireRecoveryResult(t, "inspect live backup", err)
				if !preview.Installed || preview.ProfileID != owner {
					t.Fatalf("expected installed profile %q, got %+v", owner, preview)
				}
				requireRecoveryResult(t, "replace retired generation with live backup", menu.RestoreProfile(ctx, preview.Ticket, preview.Name))
				verify(t, menu, false)
				rollback, err := menu.RollbackInfo(ctx)
				requireRecoveryResult(t, "inspect retired rollback generation", err)
				if rollback == nil || rollback.ProfileID != owner {
					t.Fatalf("expected rollback for profile %q, got %+v", owner, rollback)
				}
				requireRecoveryResult(t, "roll back to retired generation", menu.RestoreProfile(ctx, rollback.Ticket, rollback.Name))
				verify(t, menu, true)
				requireRecoveryResult(t, "close before restart", store.Close())
				store, owner, err = storage.Open(ctx, home)
				requireRecoveryResult(t, "reopen rollback", err)
				menu = core.NewMenu(owner, store)
				verify(t, menu, true)
				newValue := "4"
				replacement := source(core.SourceCommand{Action: "attribute", ParentID: otherEntity.ID, Name: "Replacement", ValueType: "decimal", Value: &newValue})
				snapshot, err := menu.Projects(ctx)
				requireRecoveryResult(t, "catalog after restart", err)
				for _, entry := range snapshot.Projects {
					if entry.ID == project.ID {
						_, err = menu.LaunchProject(ctx, entry.ID, entry.Revision, snapshot.Environment.Revision)
						requireRecoveryResult(t, "open for repair", err)
					}
				}
				scope = activeRecoveryScope(t, ctx, menu)
				detail, err = menu.FocusDetail(ctx, scope, receipt.FocusID)
				requireRecoveryResult(t, "read revisions", err)
				sheet, chart = detail.Elements[0], detail.Elements[1]
				binding = core.Binding{Kind: "entity", EntityID: otherEntity.ID, AttributeID: replacement.ID}
				requireRecoveryResult(t, "repair Spreadsheet", writeSheet(binding))
				requireRecoveryResult(t, "repair Chart", writeChart(binding))
				_, err = menu.ReturnFromProject(ctx, project.ID, scope.EnvironmentRevision, false)
				requireRecoveryResult(t, "return after repair", err)
				verify(t, menu, false)
			})
		})
	}
}

func activeRecoveryScope(t *testing.T, ctx context.Context, menu *core.Menu) core.FocusScope {
	t.Helper()
	snapshot, err := menu.Projects(ctx)
	requireRecoveryResult(t, "read active Project scope", err)
	if snapshot.ActiveProject == nil || snapshot.Workspaces == nil {
		t.Fatal("expected an active Project and Workspace")
	}
	return core.FocusScope{
		ProjectID: snapshot.ActiveProject.ID, WorkspaceID: snapshot.Workspaces.Selected,
		EnvironmentRevision: snapshot.Environment.Revision, WorkspaceRevision: snapshot.Workspaces.Revision,
	}
}

func requireRecoveryResult(t *testing.T, action string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", action, err)
	}
}
