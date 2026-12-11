# Needs DECIONIS_POLICY_TOKEN: a delegated policy token with policy:authoring:read and
# policy:authoring:propose. Creating the resource opens a proposal; a person accepts or rejects
# it in the Decionis workspace.
resource "decionis_policy_proposal" "payments" {
  policy_id   = "00000000-0000-4000-8000-000000000001" # placeholder: your policy id
  environment = "sandbox"
  rationale   = "Payments from agents follow the treasury limits."

  # The full candidate PolicyContent. Build it with jsonencode() so formatting never forces a
  # new proposal.
  content = jsonencode({
    schemaVersion  = 1
    title          = "Agent payments"
    domain         = "payments"
    purpose        = "Decide which payments an agent may send on its own."
    businessUnit   = "Treasury"
    jurisdictions  = []
    classification = "INTERNAL"
    impact         = "HIGH"
    effectiveFrom  = null
    effectiveTo    = null
    clauses = [{
      id            = "limits"
      text          = "Payments of 10,000 or more need the CFO."
      citationIds   = []
      ruleIds       = ["escalate-large"]
      disposition   = "ENCODED"
      justification = null
    }]
    citations = []
    sources   = []
    encoded = {
      format = "decionis.protocol/v1"
      document = {
        rules = [{
          rule_id         = "escalate-large"
          name            = "ESCALATE-LARGE"
          decision_domain = "*"
          when            = { field = "amount", operator = "GTE", value = 10000 }
          then            = { action = "ESCALATE", assignee_role = "CFO" }
          enabled         = true
          priority        = 200
        }]
      }
    }
    base          = null
    inputSchema   = null
    referenceData = []
    engineVersion = null
    extensions    = []
  })
}

# Where a person reviews the proposal.
output "review_at" {
  value = decionis_policy_proposal.payments.workspace_url
}
