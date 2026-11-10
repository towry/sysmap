# Fictional code for the shop map; not a payment implementation.
defmodule ExampleShop.Ledger do
  def post_entry(amount), do: {:example_entry, amount}
end
