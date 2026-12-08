INSERT INTO element_types VALUES('wb05.spreadsheet'),('wb02.chart');
CREATE TABLE sheet_cells(
 sheet TEXT NOT NULL REFERENCES focus_elements(id) ON DELETE CASCADE,
 row_id TEXT NOT NULL,column_id TEXT NOT NULL,
 input TEXT NOT NULL CHECK(length(CAST(input AS BLOB))<=4096),
 structure TEXT NOT NULL,format TEXT NOT NULL,sources TEXT NOT NULL,bindings TEXT NOT NULL,
 PRIMARY KEY(sheet,row_id,column_id)
) STRICT, WITHOUT ROWID;
CREATE TABLE sheet_axis_history(id TEXT PRIMARY KEY, sheet TEXT NOT NULL REFERENCES focus_elements(id) ON DELETE CASCADE) STRICT;
CREATE TABLE projection_clock(id INTEGER PRIMARY KEY CHECK(id=1), revision INTEGER NOT NULL) STRICT;
INSERT INTO projection_clock VALUES(1,1);
CREATE TRIGGER computed_content_change AFTER UPDATE OF content_revision ON focus_elements BEGIN UPDATE projection_clock SET revision=revision+1 WHERE id=1; END;

CREATE TRIGGER computed_source_change AFTER UPDATE ON native_sources BEGIN UPDATE projection_clock SET revision=revision+1 WHERE id=1; END;
CREATE TRIGGER computed_source_add AFTER INSERT ON native_sources BEGIN UPDATE projection_clock SET revision=revision+1 WHERE id=1; END;
CREATE TABLE sheet_dependencies(
 sheet TEXT NOT NULL,row_id TEXT NOT NULL,column_id TEXT NOT NULL,slot INTEGER NOT NULL,
 target TEXT NOT NULL,binding TEXT NOT NULL,cost INTEGER NOT NULL CHECK(cost BETWEEN 1 AND 4096),
 PRIMARY KEY(sheet,row_id,column_id,slot),
 FOREIGN KEY(sheet,row_id,column_id) REFERENCES sheet_cells(sheet,row_id,column_id) ON DELETE CASCADE
) STRICT, WITHOUT ROWID;
CREATE INDEX sheet_dependency_targets ON sheet_dependencies(target);

CREATE TRIGGER computed_element_remove AFTER DELETE ON focus_elements BEGIN UPDATE projection_clock SET revision=revision+1 WHERE id=1; UPDATE sheet_dependencies SET cost=1 WHERE target=OLD.id; END;
