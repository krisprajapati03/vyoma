-- Customer loyalty: look up customers, attach them to a bill, redeem points. A plan can switch the module off
-- (auth.ModulePerms["loyalty"]), which removes this permission from everybody in that restaurant.
INSERT INTO permissions (code, description) VALUES
 ('customer.manage', 'Customers and loyalty points: look up, attach to a bill, redeem points');

-- roles are fixed for every restaurant: owner, manager and cashier get it; waiter and kitchen do not
INSERT INTO role_permissions (role_id, permission_code)
SELECT r.id, 'customer.manage' FROM roles r WHERE r.brand_id IS NULL AND r.code IN ('owner', 'manager', 'cashier');
