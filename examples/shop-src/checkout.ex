# Fictional code for the shop map; not an order implementation.
defmodule ExampleShop.Checkout do
  def submit(items), do: {:example_order, items}
end
