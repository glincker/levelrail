-- An app holding ${apps.<name>.url} needs a redeploy when that app's address changes; this flags it as pending.
CREATE TRIGGER desired_services_app_ref_dirty
AFTER UPDATE OF domains, port ON desired_services
WHEN OLD.domains IS NOT NEW.domains OR OLD.port IS NOT NEW.port
BEGIN
    UPDATE desired_services SET env_dirty = 1
    WHERE name <> NEW.name AND instr(env, '${apps.' || NEW.name || '.') > 0;
END;
