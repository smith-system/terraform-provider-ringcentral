data "ringcentral_phone_numbers" "company" {
  usage_types = ["MainCompanyNumber", "CompanyNumber", "AdditionalCompanyNumber"]
}

output "company_numbers" {
  value = data.ringcentral_phone_numbers.company.phone_numbers[*].phone_number
}
