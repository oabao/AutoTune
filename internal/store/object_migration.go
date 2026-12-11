package store

import (
	"gorm.io/gorm"

	"rsi-platform/internal/model"
)

var objectTables = [...]string{"workloads", "optimization_goals", "optimization_tasks"}

// migrateObjects runs inside one transaction with schema migration. The old
// resource FK stays queryable, even when its workbench registry key differs.
func migrateObjects(tx *gorm.DB) error {
	if err := tx.Exec(`UPDATE programs p SET registry_key = substr(v.id, 5)
		FROM program_versions v WHERE v.program_id = p.id AND
		v.id = 'pvr_' || substr(p.id, 5) AND p.id LIKE 'prg!_%' ESCAPE '!'
		AND length(p.id) > 4 AND p.organization_id = 'org_default'
		AND p.project_id = 'prj_default' AND coalesce(p.registry_key, '') = ''`).Error; err != nil {
		return err
	}
	if err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS programs_object_id_key
		ON programs ((coalesce(nullif(registry_key, ''), id)))`).Error; err != nil {
		return err
	}
	// Legacy SQL writers supply only program_id. Reject conflicting explicit
	// projections at the same boundary, including writes outside the repository.
	if err := tx.Exec(`CREATE OR REPLACE FUNCTION rsi_bind_program_object() RETURNS trigger
		LANGUAGE plpgsql AS $$
		DECLARE owner_id text;
		BEGIN
			IF coalesce(NEW.program_id, '') = '' AND NEW.object_kind = 'program' AND NEW.object_id <> '' THEN
				SELECT id INTO NEW.program_id FROM programs
				WHERE coalesce(nullif(registry_key, ''), id) = NEW.object_id;
				IF NOT FOUND THEN
					RAISE EXCEPTION 'unknown program object %', NEW.object_id;
				END IF;
			END IF;
			SELECT registry_key INTO owner_id FROM programs WHERE id = NEW.program_id FOR SHARE;
			owner_id := coalesce(nullif(owner_id, ''), NEW.program_id);
			IF TG_OP = 'UPDATE' AND NEW.program_id IS DISTINCT FROM OLD.program_id AND
				(NEW.object_kind, NEW.object_id) IS NOT DISTINCT FROM (OLD.object_kind, OLD.object_id) THEN
				NEW.object_kind := 'program';
				NEW.object_id := owner_id;
			ELSIF coalesce(NEW.object_kind, '') = '' AND coalesce(NEW.object_id, '') = '' THEN
				NEW.object_kind := 'program';
				NEW.object_id := owner_id;
			END IF;
			IF NEW.object_kind IS DISTINCT FROM 'program' OR NEW.object_id IS DISTINCT FROM owner_id THEN
				RAISE EXCEPTION 'object (%, %) conflicts with program_id % (expected %)', NEW.object_kind, NEW.object_id, NEW.program_id, owner_id;
			END IF;
			RETURN NEW;
		END; $$`).Error; err != nil {
		return err
	}
	for _, table := range objectTables {
		if err := tx.Exec(`UPDATE ` + table + ` r SET object_kind = 'program',
			object_id = coalesce((SELECT nullif(p.registry_key, '') FROM programs p WHERE p.id = r.program_id), r.program_id)
			WHERE coalesce(r.object_kind, '') = '' AND coalesce(r.object_id, '') = ''`).Error; err != nil {
			return err
		}
		if err := tx.Exec(`UPDATE ` + table + ` r SET object_id = p.registry_key FROM programs p
			WHERE r.program_id = p.id AND r.object_kind = 'program' AND r.object_id = r.program_id
			AND coalesce(p.registry_key, '') <> '' AND r.object_id <> p.registry_key`).Error; err != nil {
			return err
		}
		if err := tx.Exec("DROP TRIGGER IF EXISTS rsi_program_object ON " + table).Error; err != nil {
			return err
		}
		if err := tx.Exec("CREATE TRIGGER rsi_program_object BEFORE INSERT OR UPDATE OF program_id, object_kind, object_id ON " +
			table + " FOR EACH ROW EXECUTE FUNCTION rsi_bind_program_object()").Error; err != nil {
			return err
		}
	}
	return nil
}

// BindRegistryKey handles an older program row created by SaveBuildSpec before
// any task/version existed. Update its resource projections atomically.
func (r *Repository) BindRegistryKey(programID, key string) error {
	return r.db.Transaction(func(tx *gorm.DB) error {
		// An ordinary resource program has its own initial version. Only the
		// deterministic workbench version, or its older build-only row, can
		// establish this registration.
		update := tx.Model(&model.Program{}).Where("id = ?", programID).
			Where(`registry_key = ? OR (coalesce(registry_key, '') = '' AND
				(EXISTS (SELECT 1 FROM program_versions WHERE program_id = programs.id AND id = ?) OR
				(status = 'READY' AND NOT EXISTS (SELECT 1 FROM program_versions WHERE program_id = programs.id))))`, key, "pvr_"+key).
			Update("registry_key", key)
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrVersionConflict
		}
		for _, table := range objectTables {
			if err := tx.Table(table).Where("program_id = ?", programID).
				Updates(map[string]interface{}{"object_kind": model.ProgramKind, "object_id": key}).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
