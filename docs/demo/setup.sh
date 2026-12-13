#!/bin/sh
# Makes the made-up repository the demo is recorded in: acme/storefront, a
# small shop's cart with a bug in its total, and an origin to push to.
# Usage: setup.sh DIR. Everything is made under DIR, which must not exist.
set -eu
dir=${1:?usage: setup.sh DIR}
[ ! -e "$dir" ] || { echo "setup.sh: $dir exists" >&2; exit 1; }
remote=$dir/remote/acme/storefront.git
repo=$dir/src/github.com/acme/storefront
mkdir -p "$remote" "$repo"
git init -q --bare -b main "$remote"
cd "$repo"
git init -q -b main
git remote add origin "$remote"

cat > README.md <<'MD'
# storefront

The cart and checkout of the Acme shop.
MD
cat > package.json <<'JSON'
{ "name": "storefront", "private": true, "type": "module", "scripts": { "test": "node --test" } }
JSON
mkdir -p src
cat > src/cart.js <<'JS'
// A cart: items with a price in cents and a quantity, and a discount code.
export function subtotal(items) {
  return items.reduce((sum, item) => sum + item.price * item.quantity, 0);
}

export function total(items, discount = 0) {
  const sum = subtotal(items);
  // The discount is a percentage off the subtotal
  return Math.round(sum - sum * discount - sum * discount);
}
JS
cat > src/cart.test.js <<'JS'
import { test } from "node:test";
import assert from "node:assert/strict";
import { subtotal, total } from "./cart.js";

const items = [{ price: 1200, quantity: 2 }, { price: 450, quantity: 1 }];

test("subtotal adds up every item", () => {
  assert.equal(subtotal(items), 2850);
});

test("total takes the discount off once", () => {
  assert.equal(total(items, 0.1), 2565);
});
JS
git add -A
git commit -q -m "Start the cart"
git commit -q --allow-empty -m "Add the checkout page"
git push -q -u origin main
echo "$repo"
