#!/bin/sh
# Makes the made-up repositories the demo is shot in, as ROOT/acme/api and
# ROOT/acme/storefront (a small shop's cart), each with an origin in
# ORIGINS to be up to date with.
# Usage: setup.sh ROOT ORIGINS. ROOT/acme must not exist.
set -eu
root=${1:?usage: setup.sh ROOT ORIGINS}
origins=${2:?usage: setup.sh ROOT ORIGINS}
[ ! -e "$root/acme" ] || { echo "setup.sh: $root/acme exists" >&2; exit 1; }

# repo NAME: a repository with an origin, entered
repo() {
  git init -q --bare -b main "$origins/acme/$1.git"
  mkdir -p "$root/acme/$1"
  cd "$root/acme/$1"
  git init -q -b main
  git remote add origin "$origins/acme/$1.git"
}

repo api
cat > README.md <<'MD'
# api

The API of the Acme shop.
MD
git add -A
git commit -q -m "Start the API"
git push -q -u origin main

repo storefront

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
