-- CRM switch per restaurant: show the veg / non-veg mark on the guest QR menu (a pure-veg restaurant turns it off).
ALTER TABLE core.brands ADD COLUMN show_food_type boolean NOT NULL DEFAULT true;
