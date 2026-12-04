-- Records openings made without a subnet limit, and the subnet they were opened on.
ALTER TABLE app_lan_open ADD COLUMN unrestricted INTEGER NOT NULL DEFAULT 0;
ALTER TABLE app_lan_open ADD COLUMN subnet TEXT NOT NULL DEFAULT '';
